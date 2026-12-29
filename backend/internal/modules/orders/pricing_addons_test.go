package orders_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/orders"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateOrderDomainTLDMatrixPricing(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		assert.Equal(t, "com", tld)
		return &domain.TLDPricing{
			TLD: "com", Active: true, MinYears: 1, MaxYears: 5,
			RegisterPrices: map[string]int64{"1": 150000, "2": 280000, "3": 400000},
			RenewPrices:    map[string]int64{"1": 160000},
			TransferPrice:  120000,
		}, nil
	}
	svc := orders.New(e.deps)

	res, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "example.com", DomainYears: 3}},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(400000), res.Items[0].UnitPrice, "3-year matrix total, not perYear*years")

	var opts struct {
		DomainRenewPerYear int64 `json:"domain_renew_per_year"`
	}
	require.NoError(t, json.Unmarshal(res.Items[0].Options, &opts))
	assert.Equal(t, int64(160000), opts.DomainRenewPerYear, "renewal rate frozen from the TLD's year-1 renew price")
}

func TestCreateOrderDomainTLDTransferFlatPrice(t *testing.T) {
	e := newFixture()
	takenDomain(e)
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{TLD: "com", Active: true, MinYears: 1, MaxYears: 10, TransferPrice: 120000}, nil
	}
	svc := orders.New(e.deps)

	res, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_transfer", Domain: "example.com", EPPCode: "epp"}},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(120000), res.Items[0].UnitPrice)
}

func TestCreateOrderDomainTLDYearsOutOfBounds(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{
			TLD: "com", Active: true, MinYears: 1, MaxYears: 2,
			RegisterPrices: map[string]int64{"1": 150000, "2": 280000},
		}, nil
	}
	svc := orders.New(e.deps)

	_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "example.com", DomainYears: 5}},
	})
	require.Error(t, err)
	ae := apperr.From(err)
	assert.Equal(t, apperr.CodeValidation, ae.Code)
	require.NotEmpty(t, ae.Details)
	assert.Equal(t, "items[0].domain_years", ae.Details[0].Field)
}

func TestCreateOrderDomainTLDMissingYearPrice(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{
			TLD: "com", Active: true, MinYears: 1, MaxYears: 10,
			RegisterPrices: map[string]int64{"1": 150000},
		}, nil
	}
	svc := orders.New(e.deps)

	_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "example.com", DomainYears: 4}},
	})
	require.Error(t, err)
	assert.Equal(t, apperr.CodeValidation, apperr.From(err).Code)
}

// A domain is only sold when its extension has an ACTIVE Domain Pricing row:
// the registrar's own (cost) quote must never become the selling price.
func TestCreateOrderDomainExtensionNotOffered(t *testing.T) {
	notOffered := map[string]func(context.Context, string) (*domain.TLDPricing, error){
		"no pricing row": func(_ context.Context, _ string) (*domain.TLDPricing, error) {
			return nil, apperr.NotFound("tld pricing")
		},
		"nil row": func(_ context.Context, _ string) (*domain.TLDPricing, error) { return nil, nil },
		"inactive row": func(_ context.Context, tld string) (*domain.TLDPricing, error) {
			return &domain.TLDPricing{TLD: tld, Active: false, MinYears: 1, MaxYears: 10, RegisterPrices: map[string]int64{"1": 999999}}, nil
		},
	}
	for name, lookup := range notOffered {
		for _, itemType := range []string{"domain_register", "domain_transfer"} {
			t.Run(name+"/"+itemType, func(t *testing.T) {
				e := newFixture()
				e.tldPricing.GetByTLDFn = lookup
				e.registrar.CheckAvailabilityFn = func(_ context.Context, names []string) ([]ports.DomainAvailability, error) {
					t.Fatal("an extension that is not on sale must be refused before the registrar is asked")
					return nil, nil
				}
				svc := orders.New(e.deps)

				_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
					Items: []orders.OrderItemRequest{{ItemType: itemType, Domain: "example.co.id", EPPCode: "epp"}},
				})
				require.Error(t, err)
				ae := apperr.From(err)
				assert.Equal(t, apperr.CodeValidation, ae.Code)
				require.NotEmpty(t, ae.Details)
				assert.Equal(t, "items[0].domain", ae.Details[0].Field)
				assert.Contains(t, ae.Details[0].Message, ".co.id")
				assert.Contains(t, ae.Details[0].Message, "not offered")
			})
		}
	}
}

func TestCreateOrderDomainExtensionLookupErrorAbortsCheckout(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, _ string) (*domain.TLDPricing, error) {
		return nil, errors.New("db down")
	}
	svc := orders.New(e.deps)

	_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "example.com"}},
	})
	require.Error(t, err)
	assert.NotEqual(t, apperr.CodeValidation, apperr.From(err).Code,
		"an infrastructure failure is not 'extension not offered'")
}

// Premium overrides and length tiers re-price a domain inside an extension that
// is on sale; they cannot make an extension the shop does not carry sellable.
func TestCreateOrderDomainPremiumCannotSellAnUnofferedExtension(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, _ string) (*domain.TLDPricing, error) {
		return nil, apperr.NotFound("tld pricing")
	}
	e.premiumPricing.GetByNameFn = func(_ context.Context, name string) (*domain.PremiumDomainPricing, error) {
		return &domain.PremiumDomainPricing{DomainName: name, RegisterPrice: 9000000}, nil
	}
	e.premiumLengthPricing.GetByTLDAndLengthFn = func(_ context.Context, _ string, _ int) (*domain.PremiumLengthPricing, error) {
		return &domain.PremiumLengthPricing{Price: 7000000}, nil
	}
	svc := orders.New(e.deps)

	_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "ab.ac.id"}},
	})
	require.Error(t, err)
	assert.Equal(t, apperr.CodeValidation, apperr.From(err).Code)
}

func TestCreateOrderDomainPremiumOverride(t *testing.T) {
	e := newFixture()
	e.premiumPricing.GetByNameFn = func(_ context.Context, name string) (*domain.PremiumDomainPricing, error) {
		assert.Equal(t, "shop.com", name)
		return &domain.PremiumDomainPricing{DomainName: name, RegisterPrice: 9000000, RenewPrice: 8000000, TransferPrice: 5000000}, nil
	}
	// Even with a TLD row configured, the exact premium override must win.
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{TLD: "com", Active: true, RegisterPrices: map[string]int64{"1": 150000}}, nil
	}
	svc := orders.New(e.deps)

	res, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "shop.com", DomainYears: 2}},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(9000000*2), res.Items[0].UnitPrice)
}

func TestCreateOrderDomainPremiumLengthTier(t *testing.T) {
	e := newFixture()
	e.premiumLengthPricing.GetByTLDAndLengthFn = func(_ context.Context, tld string, charLength int) (*domain.PremiumLengthPricing, error) {
		assert.Equal(t, "id", tld)
		assert.Equal(t, 2, charLength)
		return &domain.PremiumLengthPricing{TLD: "id", CharLength: 2, Price: 485000000}, nil
	}
	// Even with a TLD row configured, the length-tier match must win.
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{TLD: "id", Active: true, RegisterPrices: map[string]int64{"1": 150000}}, nil
	}
	svc := orders.New(e.deps)

	res, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{ItemType: "domain_register", Domain: "ab.id"}},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(485000000), res.Items[0].UnitPrice)
}

func TestCreateOrderDomainWithAddons(t *testing.T) {
	e := newFixture()
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{
			TLD: "com", Active: true, MinYears: 1, MaxYears: 10,
			RegisterPrices: map[string]int64{"1": 150000, "2": 280000},
			RenewPrices:    map[string]int64{"1": 160000},
		}, nil
	}
	e.domainAddons.ListActiveFn = func(_ context.Context) ([]domain.DomainAddon, error) {
		return []domain.DomainAddon{
			{ID: 1, Key: "id_protection", Price: 20000, Active: true},
			{ID: 2, Key: "dns_management", Price: 15000, Active: true},
		}, nil
	}
	svc := orders.New(e.deps)

	res, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{
			ItemType: "domain_register", Domain: "example.com", DomainYears: 2,
			DomainAddons: []string{"id_protection", "dns_management"},
		}},
	})
	require.NoError(t, err)
	// 280000 (2-year matrix total) + (20000 + 15000 addons) × 2 years.
	assert.Equal(t, int64(280000+(20000+15000)*2), res.Items[0].UnitPrice)

	var opts struct {
		DomainRenewPerYear int64    `json:"domain_renew_per_year"`
		DomainAddons       []string `json:"domain_addons"`
	}
	require.NoError(t, json.Unmarshal(res.Items[0].Options, &opts))
	assert.Equal(t, int64(160000+20000+15000), opts.DomainRenewPerYear)
	assert.ElementsMatch(t, []string{"id_protection", "dns_management"}, opts.DomainAddons)
}

func TestCreateOrderDomainUnknownAddonRejected(t *testing.T) {
	e := newFixture()
	e.domainAddons.ListActiveFn = func(_ context.Context) ([]domain.DomainAddon, error) {
		return []domain.DomainAddon{{ID: 1, Key: "id_protection", Price: 20000, Active: true}}, nil
	}
	svc := orders.New(e.deps)

	_, err := svc.CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{{
			ItemType: "domain_register", Domain: "example.com",
			DomainAddons: []string{"dns_management"},
		}},
	})
	require.Error(t, err)
	ae := apperr.From(err)
	assert.Equal(t, apperr.CodeValidation, ae.Code)
	require.NotEmpty(t, ae.Details)
	assert.Equal(t, "items[0].domain_addons", ae.Details[0].Field)
}

// .id is taxed, .my.id is exempt, and hosting follows the global rate; the
// coupon covers hosting only, so it must not lower the .id tax.
func TestCreateOrderPerTLDTaxRate(t *testing.T) {
	e := newFixture()
	rates := map[string]float64{"id": 5, "my.id": 0}
	price := e.tldPricing.GetByTLDFn
	e.tldPricing.GetByTLDFn = func(ctx context.Context, tld string) (*domain.TLDPricing, error) {
		p, err := price(ctx, tld)
		rate := rates[tld]
		p.TaxRate = &rate
		return p, err
	}
	e.settings.GetBoolFn = func(_ context.Context, key string, def bool) (bool, error) {
		return def || key == "billing.tax_enabled", nil
	}
	withCoupon(e, couponFixture(func(c *domain.Coupon) { c.AppliesTo = json.RawMessage(`[10]`) }))
	var billed ports.CreateInvoiceInput
	create := e.invoices.CreateInvoiceFn
	e.invoices.CreateInvoiceFn = func(ctx context.Context, in ports.CreateInvoiceInput) (*domain.Invoice, error) {
		billed = in
		return create(ctx, in)
	}

	res, err := orders.New(e.deps).CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		CouponCode: "SAVE10",
		Items: []orders.OrderItemRequest{
			productItem(), // 50.000 + 10.000 setup
			{ItemType: "domain_register", Domain: "toko.id"},
			{ItemType: "domain_register", Domain: "toko.my.id"},
		},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 5_000, res.Order.Discount)
	// hosting (60.000 - 5.000) * 11% + .id 150.000 * 5% + .my.id 0
	assert.EqualValues(t, 6_050+7_500, res.Order.TaxTotal)
	assert.EqualValues(t, 360_000-5_000+13_550, res.Order.Total)

	require.Len(t, billed.Items, 3)
	assert.Nil(t, billed.Items[0].TaxRate)
	assert.InDelta(t, 5, *billed.Items[1].TaxRate, 0)
	assert.InDelta(t, 0, *billed.Items[2].TaxRate, 0)
	assert.Equal(t, []int64{5_000, 0, 0},
		[]int64{billed.Items[0].Discount, billed.Items[1].Discount, billed.Items[2].Discount})
}
