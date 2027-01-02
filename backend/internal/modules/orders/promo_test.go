package orders_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/orders"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// promoEnv is adminEnv with promotions running: product 10 monthly (normally
// 50.000 + 10.000 setup) for 20.000 and one year of .id (normally 150.000) for
// 15.000.
func promoEnv(t *testing.T, renews bool) (*testEnv, *orders.Service) {
	e, _ := adminEnv()
	e.promos.ActivePromosFn = func(_ context.Context, at time.Time) (domain.PromoPrices, error) {
		assert.Equal(t, testNow, at)
		return domain.PromoPrices{
			{ProductID: 10, Cycle: domain.CycleMonthly, Price: 20_000, Renews: renews},
			{TLD: "id", Years: 1, Price: 15_000, Renews: renews},
		}, nil
	}
	return e, orders.New(e.deps)
}

func domainItem(kind, name string, years int) orders.OrderItemRequest {
	it := orders.OrderItemRequest{ItemType: kind, Domain: name, DomainYears: years}
	if kind == "domain_transfer" {
		it.EPPCode = "EPP-1"
	}
	return it
}

func TestPromoPriceIsChargedAndRenewsAsConfigured(t *testing.T) {
	for _, tc := range []struct {
		renews        bool
		wantRecurring int64
	}{{false, 50_000}, {true, 20_000}} {
		e, svc := promoEnv(t, tc.renews)
		res, err := svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
			Items: []orders.OrderItemRequest{productItem(), domainItem("domain_register", "toko.id", 1)},
		})
		require.NoError(t, err)
		assert.EqualValues(t, 20_000, res.Items[0].UnitPrice)
		assert.EqualValues(t, 10_000, res.Items[0].SetupFee, "the setup fee keeps its price")
		assert.EqualValues(t, 15_000, res.Items[1].UnitPrice)

		require.NoError(t, svc.ActivateOrder(context.Background(), 100))
		assert.Equal(t, tc.wantRecurring, e.created[0].RecurringAmount)
		assert.EqualValues(t, 150_000, e.domCreated[0].RecurringAmount, "a domain renews at the renew price")
	}
}

func TestPromoCoversOnlyItsOwnTerm(t *testing.T) {
	_, svc := promoEnv(t, false)
	res, err := svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{
			domainItem("domain_register", "toko.id", 2), domainItem("domain_register", "toko.com", 1),
		},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 300_000, res.Items[0].UnitPrice)
	assert.EqualValues(t, 150_000, res.Items[1].UnitPrice)
}

func TestPromoDoesNotTouchTransfersOrPremiumNames(t *testing.T) {
	e, svc := promoEnv(t, false)
	e.registrar.CheckAvailabilityFn = nil // registered names: transferable
	res, err := svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{domainItem("domain_transfer", "toko.id", 1)},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 150_000, res.Items[0].UnitPrice)

	e, svc = promoEnv(t, false)
	e.premiumPricing.GetByNameFn = func(_ context.Context, name string) (*domain.PremiumDomainPricing, error) {
		return &domain.PremiumDomainPricing{DomainName: name, RegisterPrice: 900_000, RenewPrice: 800_000}, nil
	}
	res, err = svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{domainItem("domain_register", "emas.id", 1)},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 900_000, res.Items[0].UnitPrice)
}

func TestPromoDomainWithoutRenewPriceRenewsAtTheNormalPrice(t *testing.T) {
	e, svc := promoEnv(t, false)
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{TLD: tld, Active: true, MinYears: 1, MaxYears: 1,
			RegisterPrices: map[string]int64{"1": 150_000}}, nil
	}
	_, err := svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{domainItem("domain_register", "toko.id", 1)},
	})
	require.NoError(t, err)
	require.NoError(t, svc.ActivateOrder(context.Background(), 100))
	assert.EqualValues(t, 150_000, e.domCreated[0].RecurringAmount)
}

func TestPromoCombinesWithARecurringCoupon(t *testing.T) {
	e, svc := promoEnv(t, false)
	coupon := &domain.Coupon{ID: 3, Code: "HEMAT", Type: domain.CouponPercentage, Value: 10, Recurring: true, Active: true}
	e.coupons.GetByCodeFn = func(context.Context, string) (*domain.Coupon, error) { return coupon, nil }
	e.coupons.GetByIDFn = func(context.Context, int64) (*domain.Coupon, error) { return coupon, nil }
	res, err := svc.CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{productItem()}, CouponCode: "HEMAT",
	})
	require.NoError(t, err)
	assert.EqualValues(t, 2_000, res.Order.Discount, "10% of the promotional price")
	require.NoError(t, svc.ActivateOrder(context.Background(), 100))
	assert.EqualValues(t, 45_000, e.created[0].RecurringAmount, "10% off the normal price")
}

func TestAdminOverrideDuringAPromo(t *testing.T) {
	for _, tc := range []struct {
		renew         bool
		wantRecurring int64
	}{{false, 50_000}, {true, 5_000}} {
		e, svc := promoEnv(t, false)
		_, err := svc.AdminCreateOrder(context.Background(), 1, orders.AdminOrderRequest{
			ClientID: 7, ApplyToRenewals: tc.renew,
			Items: []orders.AdminOrderItemRequest{adminItem(productItem(), rupiah(5_000))},
		})
		require.NoError(t, err)
		require.NoError(t, svc.ActivateOrder(context.Background(), 100))
		assert.Equal(t, tc.wantRecurring, e.created[0].RecurringAmount)
	}
}

func TestPromoLookupFailureStopsTheOrder(t *testing.T) {
	e := newFixture()
	e.promos.ActivePromosFn = func(context.Context, time.Time) (domain.PromoPrices, error) {
		return nil, apperr.Internal(assert.AnError)
	}
	_, err := orders.New(e.deps).CreateOrder(context.Background(), 7, "", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{productItem()},
	})
	assert.Equal(t, apperr.CodeInternal, apperr.From(err).Code)
}
