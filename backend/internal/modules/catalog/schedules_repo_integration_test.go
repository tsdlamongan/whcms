//go:build integration

package catalog_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/catalog"
	"github.com/tsdlamongan/whcms/backend/internal/platform/db"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type schedFixture struct {
	d       *db.DB
	repo    *catalog.Repo
	product *domain.Product
	tldID   int64
	tld     string
}

// newSchedFixture has a product at 50.000 monthly and an extension at 150.000
// for one year and 290.000 for two (its three-year price is out of range).
func newSchedFixture(t *testing.T) *schedFixture {
	t.Helper()
	ctx := context.Background()
	d := testDB(t)
	f := &schedFixture{d: d, repo: catalog.NewRepo(d), tld: "t" + tag()}
	g := newGroupFixture(t, f.repo, d, f.tld)
	f.product = newProductFixture(t, f.repo, d, g.ID, f.tld, nil)
	require.NoError(t, f.repo.UpsertPricing(ctx, &domain.ProductPricing{ProductID: f.product.ID, Cycle: domain.CycleMonthly, Price: 50_000, SetupFee: 7_000}))
	require.NoError(t, d.Pool().QueryRow(ctx, `
		INSERT INTO tld_pricing (tld, registrar_id, min_years, max_years, register_prices)
		VALUES ($1, (SELECT id FROM registrars ORDER BY id LIMIT 1), 1, 2, '{"1":150000,"2":290000,"3":400000}')
		RETURNING id`, f.tld).Scan(&f.tldID))
	t.Cleanup(func() { _, _ = d.Pool().Exec(ctx, `DELETE FROM tld_pricing WHERE id = $1`, f.tldID) })
	return f
}

func (f *schedFixture) create(t *testing.T, starts time.Time, ends *time.Time, product, tld int64) *domain.PriceSchedule {
	t.Helper()
	s := &domain.PriceSchedule{Name: "IT " + f.tld, StartsAt: starts, EndsAt: ends, Items: []domain.PriceScheduleItem{
		{ProductID: &f.product.ID, Cycle: ptr(domain.CycleMonthly), Price: product},
		{TLDPricingID: &f.tldID, Years: ptr(1), Price: tld},
	}}
	require.NoError(t, f.repo.CreateSchedule(context.Background(), s))
	t.Cleanup(func() {
		_, _ = f.d.Pool().Exec(context.Background(), `DELETE FROM price_schedules WHERE id = $1`, s.ID)
	})
	return s
}

func TestRepoPriceScheduleLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newSchedFixture(t)
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	s := f.create(t, start, &end, 20_000, 15_000)

	got, err := f.repo.GetSchedule(ctx, s.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got.ItemCount)
	assert.Equal(t, s.Items, got.Items)
	assert.True(t, got.EndsAt.Equal(end))

	list, total, err := f.repo.ListSchedules(ctx, ports.ListParams{Page: 1, PerPage: 1000})
	require.NoError(t, err)
	assert.EqualValues(t, len(list), total)

	got.Name, got.Items = "Renamed", got.Items[:1]
	require.NoError(t, f.repo.UpdateSchedule(ctx, got))
	got, err = f.repo.GetSchedule(ctx, s.ID)
	require.NoError(t, err)
	assert.Equal(t, "Renamed", got.Name)
	assert.Len(t, got.Items, 1)

	// The database refuses what the service should have caught.
	bad := *got
	bad.EndsAt = &start
	assertCode(t, f.repo.UpdateSchedule(ctx, &bad), apperr.CodeValidation)
	assertCode(t, f.repo.CreateSchedule(ctx, &domain.PriceSchedule{Name: "x", StartsAt: start, EndsAt: &start}), apperr.CodeValidation)
	dup := *got
	dup.Items = []domain.PriceScheduleItem{got.Items[0], got.Items[0]}
	tx := db.NewTxManager(f.d)
	err = tx.WithinTx(ctx, func(ctx context.Context) error { return f.repo.UpdateSchedule(ctx, &dup) })
	assertCode(t, err, apperr.CodeConflict)

	require.NoError(t, f.repo.DeleteSchedule(ctx, s.ID))
	assertCode(t, f.repo.DeleteSchedule(ctx, s.ID), apperr.CodeNotFound)
	assertCode(t, f.repo.UpdateSchedule(ctx, got), apperr.CodeNotFound)
	_, err = f.repo.GetSchedule(ctx, s.ID)
	assertCode(t, err, apperr.CodeNotFound)
}

func TestRepoPriceTargets(t *testing.T) {
	f := newSchedFixture(t)
	targets, err := f.repo.ListPriceTargets(context.Background())
	require.NoError(t, err)
	assert.Contains(t, targets.Products, catalog.ProductPriceTarget{
		ProductID: f.product.ID, Name: f.product.Name, Cycle: domain.CycleMonthly, Price: 50_000})
	var years []int
	for _, x := range targets.TLDs {
		if x.TLDPricingID == f.tldID {
			years = append(years, x.Years)
		}
	}
	assert.Equal(t, []int{1, 2}, years, "only the terms on sale")
}

func TestRepoActivePromosFromStartUntilEnd(t *testing.T) {
	ctx := context.Background()
	f := newSchedFixture(t)
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	f.create(t, start, &end, 20_000, 15_000)
	later := start.Add(time.Hour)
	laterEnd := start.Add(2 * time.Hour)
	f.create(t, later, &laterEnd, 10_000, 5_000)
	f.create(t, start, nil, 99_000, 99_000) // permanent: never a promotion

	listed := func(at time.Time) (mine []int64) {
		promos, err := f.repo.ListScheduledPromos(ctx, at)
		require.NoError(t, err)
		for _, p := range promos {
			if p.ProductID != nil && *p.ProductID == f.product.ID {
				mine = append(mine, p.Price)
			}
		}
		return mine
	}
	assert.Equal(t, []int64{20_000, 10_000}, listed(start.Add(-time.Hour)), "coming ones too")
	assert.Equal(t, []int64{20_000}, listed(laterEnd))
	assert.Empty(t, listed(end))

	price := func(at time.Time) [2]int64 {
		promos, err := f.repo.ActivePromos(ctx, at)
		require.NoError(t, err)
		var out [2]int64
		if p := promos.ForProduct(f.product.ID, domain.CycleMonthly); p != nil {
			out[0] = p.Price
		}
		if p := promos.ForDomain(f.tld, 1); p != nil {
			out[1] = p.Price
		}
		return out
	}
	assert.Equal(t, [2]int64{}, price(start.Add(-time.Second)))
	assert.Equal(t, [2]int64{20_000, 15_000}, price(start))
	assert.Equal(t, [2]int64{10_000, 5_000}, price(later), "the promotion that started last wins")
	assert.Equal(t, [2]int64{20_000, 15_000}, price(laterEnd))
	assert.Equal(t, [2]int64{}, price(end))
}

func TestRepoApplyDueSchedules(t *testing.T) {
	ctx := context.Background()
	f := newSchedFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	// Applied oldest first, so the later one decides.
	second := f.create(t, now.Add(-time.Minute), nil, 70_000, 170_000)
	first := f.create(t, now.Add(-time.Hour), nil, 60_000, 160_000)
	future := f.create(t, now.Add(time.Hour), nil, 80_000, 180_000)
	// A term that is no longer priced must not come back.
	first.Items = append(first.Items, domain.PriceScheduleItem{TLDPricingID: &f.tldID, Years: ptr(9), Price: 1})
	require.NoError(t, f.repo.UpdateSchedule(ctx, first))

	apply := func() (mine []int64) {
		require.NoError(t, db.NewTxManager(f.d).WithinTx(ctx, func(ctx context.Context) error {
			done, err := f.repo.ApplyDueSchedules(ctx, now)
			for _, s := range done {
				if s.ID == first.ID || s.ID == second.ID || s.ID == future.ID {
					mine = append(mine, s.ID)
				}
			}
			return err
		}))
		return mine
	}
	assert.Equal(t, []int64{first.ID, second.ID}, apply())

	check := func(product int64, tlds string) {
		pp, err := f.repo.GetPricing(ctx, f.product.ID, domain.CycleMonthly)
		require.NoError(t, err)
		assert.Equal(t, product, pp.Price)
		assert.EqualValues(t, 7_000, pp.SetupFee)
		var raw string
		require.NoError(t, f.d.Pool().QueryRow(ctx,
			`SELECT register_prices::text FROM tld_pricing WHERE id = $1`, f.tldID).Scan(&raw))
		assert.JSONEq(t, tlds, raw)
	}
	check(70_000, `{"1":170000,"2":290000,"3":400000}`)

	// An admin edit after that is not overwritten by the next run.
	require.NoError(t, f.repo.UpsertPricing(ctx, &domain.ProductPricing{ProductID: f.product.ID, Cycle: domain.CycleMonthly, Price: 55_000, SetupFee: 7_000}))
	assert.Empty(t, apply())
	check(55_000, `{"1":170000,"2":290000,"3":400000}`)

	assertCode(t, f.repo.UpdateSchedule(ctx, first), apperr.CodeConflict)
}
