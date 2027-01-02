package catalog_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/catalog"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeScheduleStore is an in-memory catalog.ScheduleStore; err fails every call.
type fakeScheduleStore struct {
	mocks.MockPromoPriceSource
	rows []domain.PriceSchedule
	due  []domain.PriceSchedule
	err  error
}

func (f *fakeScheduleStore) ListSchedules(context.Context, ports.ListParams) ([]domain.PriceSchedule, int64, error) {
	return f.rows, int64(len(f.rows)), f.err
}

func (f *fakeScheduleStore) GetSchedule(_ context.Context, id int64) (*domain.PriceSchedule, error) {
	for i := range f.rows {
		if f.rows[i].ID == id {
			return &f.rows[i], f.err
		}
	}
	return nil, apperr.NotFound("price schedule")
}

func (f *fakeScheduleStore) CreateSchedule(_ context.Context, s *domain.PriceSchedule) error {
	s.ID = 5
	f.rows = append(f.rows, *s)
	return f.err
}

func (f *fakeScheduleStore) UpdateSchedule(_ context.Context, s *domain.PriceSchedule) error {
	f.rows = []domain.PriceSchedule{*s}
	return f.err
}

func (f *fakeScheduleStore) DeleteSchedule(context.Context, int64) error {
	f.rows = nil
	return f.err
}

func (f *fakeScheduleStore) ListPriceTargets(context.Context) (*catalog.PriceTargets, error) {
	return &catalog.PriceTargets{}, f.err
}

func (f *fakeScheduleStore) ListScheduledPromos(context.Context, time.Time) ([]domain.ScheduledPromo, error) {
	return []domain.ScheduledPromo{{ScheduleID: 5, Name: "Promo"}}, f.err
}

func (f *fakeScheduleStore) ApplyDueSchedules(context.Context, time.Time) ([]domain.PriceSchedule, error) {
	return f.due, f.err
}

func scheduleInput(f *fixtures, mut func(*catalog.PriceScheduleInput)) catalog.PriceScheduleInput {
	in := catalog.PriceScheduleInput{
		Name: "Promo akhir tahun", StartsAt: f.now, EndsAt: ptr(f.now.Add(time.Hour)),
		Items: []catalog.PriceScheduleItemInput{
			{ProductID: ptr(int64(10)), Cycle: ptr(domain.CycleMonthly), Price: ptr(int64(0))},
			{TLDPricingID: ptr(int64(3)), Years: ptr(1), Price: ptr(int64(15_000))},
		},
	}
	if mut != nil {
		mut(&in)
	}
	return in
}

func TestCreateSchedule(t *testing.T) {
	f := newFixture()
	res, err := f.svc.CreateSchedule(context.Background(), 1, scheduleInput(f, nil))
	require.NoError(t, err)
	assert.Equal(t, domain.PriceScheduleActive, res.Status)
	require.Len(t, f.sched.rows[0].Items, 2)
	assert.Zero(t, f.sched.rows[0].Items[0].Price, "a price of 0 is a free promotion")
	require.Len(t, f.audit.Entries, 1)
	assert.Equal(t, "catalog.price_schedule.create", f.audit.Entries[0].Action)

	first := func(mut func(*catalog.PriceScheduleItemInput)) func(*catalog.PriceScheduleInput) {
		return func(in *catalog.PriceScheduleInput) { mut(&in.Items[0]) }
	}
	for name, mut := range map[string]func(*catalog.PriceScheduleInput){
		"no name":          func(in *catalog.PriceScheduleInput) { in.Name = "" },
		"no start":         func(in *catalog.PriceScheduleInput) { in.StartsAt = time.Time{} },
		"no prices":        func(in *catalog.PriceScheduleInput) { in.Items = nil },
		"ends at start":    func(in *catalog.PriceScheduleInput) { in.EndsAt = &in.StartsAt },
		"already over":     func(in *catalog.PriceScheduleInput) { in.StartsAt, in.EndsAt = f.now.Add(-2*time.Hour), &f.now },
		"missing price":    first(func(it *catalog.PriceScheduleItemInput) { it.Price = nil }),
		"negative price":   first(func(it *catalog.PriceScheduleItemInput) { it.Price = ptr(int64(-1)) }),
		"no cycle":         first(func(it *catalog.PriceScheduleItemInput) { it.Cycle = nil }),
		"unknown cycle":    first(func(it *catalog.PriceScheduleItemInput) { it.Cycle = ptr(domain.BillingCycle("weekly")) }),
		"no target":        first(func(it *catalog.PriceScheduleItemInput) { it.ProductID, it.Cycle = nil, nil }),
		"two targets":      first(func(it *catalog.PriceScheduleItemInput) { it.TLDPricingID, it.Years = ptr(int64(3)), ptr(1) }),
		"product and term": first(func(it *catalog.PriceScheduleItemInput) { it.Years = ptr(1) }),
		"term too long": func(in *catalog.PriceScheduleInput) {
			in.Items[1].Years = ptr(11)
		},
		"free renewals":       func(in *catalog.PriceScheduleInput) { in.ApplyToRenewals = true },
		"domain without term": func(in *catalog.PriceScheduleInput) { in.Items[1].Years = nil },
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.CreateSchedule(context.Background(), 1, scheduleInput(f, mut))
			assertCode(t, err, apperr.CodeValidation)
		})
	}
}

// Only a product that renews can become free forever.
func TestCreateScheduleAllowsHarmlessFreePrices(t *testing.T) {
	for name, mut := range map[string]func(*catalog.PriceScheduleInput){
		"one-time product":  func(in *catalog.PriceScheduleInput) { in.Items[0].Cycle = ptr(domain.CycleOneTime) },
		"free domain":       func(in *catalog.PriceScheduleInput) { in.Items = in.Items[1:]; in.Items[0].Price = ptr(int64(0)) },
		"permanent product": func(in *catalog.PriceScheduleInput) { in.EndsAt = nil },
	} {
		f := newFixture()
		_, err := f.svc.CreateSchedule(context.Background(), 1, scheduleInput(f, func(in *catalog.PriceScheduleInput) {
			in.ApplyToRenewals = true
			mut(in)
		}))
		assert.NoError(t, err, name)
	}
}

func TestCouponMayNotMakeRenewalsFree(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	_, err := f.svc.CreateCoupon(ctx, 1, catalog.CouponInput{Code: "GRATIS", Type: "percentage", Value: 100, Recurring: true})
	assertCode(t, err, apperr.CodeValidation)
	_, err = f.svc.CreateCoupon(ctx, 1, catalog.CouponInput{Code: "GRATIS", Type: "percentage", Value: 100})
	require.NoError(t, err)

	f.coupons.GetByIDFn = func(context.Context, int64) (*domain.Coupon, error) {
		return coupon(func(c *domain.Coupon) { c.Value = 100 }), nil
	}
	_, err = f.svc.UpdateCoupon(ctx, 1, 7, catalog.CouponUpdateInput{Recurring: ptr(true)})
	assertCode(t, err, apperr.CodeValidation)
}

func TestUpdateListDeleteSchedule(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	_, err := f.svc.UpdateSchedule(ctx, 1, 5, scheduleInput(f, nil))
	assertCode(t, err, apperr.CodeNotFound)

	f.sched.rows = []domain.PriceSchedule{{ID: 5, Name: "Old", StartsAt: f.now.Add(time.Hour)}}
	list, total, err := f.svc.ListSchedules(ctx, ports.ListParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, domain.PriceScheduleScheduled, list[0].Status)

	// Ending a running promotion by moving its end into the past is allowed.
	res, err := f.svc.UpdateSchedule(ctx, 1, 5, scheduleInput(f, func(in *catalog.PriceScheduleInput) {
		in.StartsAt, in.EndsAt = f.now.Add(-2*time.Hour), ptr(f.now.Add(-time.Hour))
	}))
	require.NoError(t, err)
	assert.Equal(t, domain.PriceScheduleEnded, res.Status)
	_, err = f.svc.UpdateSchedule(ctx, 1, 5, scheduleInput(f, func(in *catalog.PriceScheduleInput) { in.Name = "" }))
	assertCode(t, err, apperr.CodeValidation)

	require.NoError(t, f.svc.DeleteSchedule(ctx, 1, 5))
	assertCode(t, f.svc.DeleteSchedule(ctx, 1, 5), apperr.CodeNotFound)
}

func TestScheduleStoreFailures(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	f.sched.rows = []domain.PriceSchedule{{ID: 5}}
	f.sched.err = assert.AnError
	_, _, err := f.svc.ListSchedules(ctx, ports.ListParams{})
	assertCode(t, err, apperr.CodeInternal)
	_, err = f.svc.PriceTargets(ctx)
	assertCode(t, err, apperr.CodeInternal)
	_, err = f.svc.ScheduledPromos(ctx)
	assertCode(t, err, apperr.CodeInternal)
	_, err = f.svc.CreateSchedule(ctx, 1, scheduleInput(f, nil))
	assertCode(t, err, apperr.CodeInternal)
	_, err = f.svc.ApplyDueSchedules(ctx)
	assertCode(t, err, apperr.CodeInternal)
	assert.Empty(t, f.audit.Entries)
}

func TestApplyDueSchedulesRefreshesTheCatalog(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	visibleFixture(f)
	_, err := f.svc.PublicCatalog(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, f.cache.m)

	n, err := f.svc.ApplyDueSchedules(ctx)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.NotEmpty(t, f.cache.m, "nothing changed")

	f.sched.due = []domain.PriceSchedule{{ID: 1}, {ID: 2}}
	n, err = f.svc.ApplyDueSchedules(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Empty(t, f.cache.m)
	require.Len(t, f.audit.Entries, 2)
	assert.Equal(t, "catalog.price_schedule.apply", f.audit.Entries[0].Action)
}

// A promotion starts and ends on time even while the catalog is cached.
func TestPublicCatalogPromotionsIgnoreTheCache(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	visibleFixture(f)
	price := func() catalog.PublicPrice {
		groups, err := f.svc.PublicCatalog(ctx)
		require.NoError(t, err)
		return groups[0].Products[0].Pricing[0]
	}
	assert.EqualValues(t, 50_000, price().Price)
	assert.Nil(t, price().RegularPrice)

	ends := f.now.Add(time.Hour)
	f.sched.ActivePromosFn = func(context.Context, time.Time) (domain.PromoPrices, error) {
		return domain.PromoPrices{{ProductID: 10, Cycle: domain.CycleMonthly, Price: 20_000, Renews: true, EndsAt: ends}}, nil
	}
	got := price()
	assert.EqualValues(t, 20_000, got.Price)
	assert.Equal(t, ptr(int64(50_000)), got.RegularPrice)
	assert.Equal(t, &ends, got.PromoEndsAt)
	assert.True(t, got.PromoRenews)

	f.sched.ActivePromosFn = nil
	assert.EqualValues(t, 50_000, price().Price)

	f.sched.ActivePromosFn = func(context.Context, time.Time) (domain.PromoPrices, error) { return nil, assert.AnError }
	_, err := f.svc.PublicCatalog(ctx)
	assertCode(t, err, apperr.CodeInternal)
}

func TestPublicProductShowsPromotion(t *testing.T) {
	f := newFixture()
	f.products.GetBySlugFn = func(context.Context, string) (*domain.Product, error) {
		return &domain.Product{ID: 10, GroupID: 1, Slug: "basic"}, nil
	}
	f.products.GetGroupByIDFn = func(context.Context, int64) (*domain.ProductGroup, error) {
		return &domain.ProductGroup{ID: 1}, nil
	}
	f.products.ListPricingFn = func(context.Context, int64) ([]domain.ProductPricing, error) {
		return []domain.ProductPricing{{Cycle: domain.CycleMonthly, Price: 50_000}}, nil
	}
	f.sched.ActivePromosFn = func(context.Context, time.Time) (domain.PromoPrices, error) {
		return domain.PromoPrices{{ProductID: 10, Cycle: domain.CycleMonthly, Price: 20_000}}, nil
	}
	p, err := f.svc.PublicProductBySlug(context.Background(), "basic")
	require.NoError(t, err)
	assert.EqualValues(t, 20_000, p.Pricing[0].Price)

	f.sched.ActivePromosFn = func(context.Context, time.Time) (domain.PromoPrices, error) { return nil, assert.AnError }
	_, err = f.svc.PublicProductBySlug(context.Background(), "basic")
	assertCode(t, err, apperr.CodeInternal)
}

func TestHandlerPriceSchedules(t *testing.T) {
	h := newApp(nil)
	const base = "/api/v1/admin/price-schedules"
	body := scheduleInput(h.fx, nil)

	resp, env := h.do(t, "POST", base, body)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "active", env.Data.(map[string]any)["status"])
	resp, env = h.do(t, "GET", base, nil)
	assert.Equal(t, 200, resp.StatusCode)
	assert.NotNil(t, env.Meta)
	for _, r := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"GET", base + "/targets", nil, 200},
		{"GET", base + "/5", nil, 200},
		{"PUT", base + "/5", body, 200},
		{"POST", base, "x", 422},
		{"PUT", base + "/5", "x", 422},
		{"GET", base + "/x", nil, 422},
		{"PUT", base + "/x", body, 422},
		{"DELETE", base + "/x", nil, 422},
		{"DELETE", base + "/5", nil, 204},
		{"DELETE", base + "/5", nil, 404},
		{"GET", base + "/5", nil, 404},
		{"PUT", base + "/5", body, 404},
	} {
		resp, _ := h.do(t, r.method, r.path, r.body)
		assert.Equal(t, r.want, resp.StatusCode, r.method+" "+r.path)
	}
	h.fx.sched.err = assert.AnError
	for _, path := range []string{base, base + "/targets", "/api/v1/admin/scheduled-promos"} {
		resp, _ := h.do(t, "GET", path, nil)
		assert.Equal(t, 500, resp.StatusCode)
	}

	// Staff may not change domain prices, whatever their permissions.
	staff := newApp(func(m *fakeMW) {
		m.identity.Role = "staff"
		m.permissions = map[string]bool{"products": true}
	})
	resp, _ = staff.do(t, "GET", base, nil)
	assert.Equal(t, 403, resp.StatusCode)
	// But they see which promotions run while they edit a normal price.
	resp, env = staff.do(t, "GET", "/api/v1/admin/scheduled-promos", nil)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Len(t, env.Data, 1)
}
