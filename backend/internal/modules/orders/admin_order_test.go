package orders_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/modules/orders"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rupiah(v int64) *int64 { return &v }

// adminEnv is the default fixture with an 11% global tax and the stored order
// readable again, so a test can activate what it just placed.
func adminEnv() (*testEnv, *ports.CreateInvoiceInput) {
	e := newFixture()
	e.settings.GetBoolFn = func(_ context.Context, key string, def bool) (bool, error) {
		return def || key == "billing.tax_enabled", nil
	}
	billed := &ports.CreateInvoiceInput{}
	invoice := e.invoices.CreateInvoiceFn
	e.invoices.CreateInvoiceFn = func(ctx context.Context, in ports.CreateInvoiceInput) (*domain.Invoice, error) {
		*billed = in
		return invoice(ctx, in)
	}
	create := e.orderRepo.CreateFn
	e.orderRepo.CreateFn = func(ctx context.Context, o *domain.Order, items []domain.OrderItem) error {
		err := create(ctx, o, items)
		order, stored := *o, append([]domain.OrderItem(nil), items...)
		e.orderRepo.GetByIDFn = func(context.Context, int64) (*domain.Order, error) { return &order, nil }
		e.orderRepo.GetItemsFn = func(context.Context, int64) ([]domain.OrderItem, error) { return stored, nil }
		return err
	}
	return e, billed
}

func adminItem(it orders.OrderItemRequest, override *int64) orders.AdminOrderItemRequest {
	return orders.AdminOrderItemRequest{OrderItemRequest: it, PriceOverride: override}
}

func TestAdminCreateOrderOverridesForThisOrderOnly(t *testing.T) {
	e, billed := adminEnv()
	// None of these gate an order an admin places.
	e.users.GetByIDFn = func(_ context.Context, id int64) (*domain.User, error) {
		return &domain.User{ID: id, Email: "unverified@example.com"}, nil
	}
	e.store.CountByClientSinceFn = func(context.Context, int64, time.Time) (int64, error) { return 99, nil }
	svc := orders.New(e.deps)

	res, err := svc.AdminCreateOrder(context.Background(), 1, orders.AdminOrderRequest{
		ClientID: 7, TaxExempt: true, Notes: "deal",
		Items: []orders.AdminOrderItemRequest{
			adminItem(productItem(), rupiah(30_000)), // normally 50.000 + 10.000 setup
			adminItem(orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.id", DomainYears: 2}, rupiah(100_000)),
			adminItem(orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.com"}, nil),
		},
	})
	require.NoError(t, err)
	assert.Equal(t, domain.OrderPending, res.Order.Status)
	assert.EqualValues(t, 280_000, res.Order.Subtotal)
	assert.Zero(t, res.Order.TaxTotal)
	assert.EqualValues(t, 280_000, res.Order.Total)
	require.Len(t, billed.Items, 3)
	assert.EqualValues(t, 30_000, billed.Items[0].Amount)
	for _, it := range billed.Items {
		require.NotNil(t, it.TaxRate)
		assert.Zero(t, *it.TaxRate)
	}
	assert.Equal(t, []*domain.Invoice{res.Invoice}, e.invoices.Notified, "the client is emailed the invoice")

	require.Len(t, e.audit.Entries, 1)
	assert.EqualValues(t, 1, e.audit.Entries[0].ActorUserID, "logged as the admin, not the client")

	require.NoError(t, svc.ActivateOrder(context.Background(), 100))
	require.Len(t, e.created, 1)
	assert.EqualValues(t, 50_000, e.created[0].RecurringAmount, "renews at the normal price")
	assert.Nil(t, e.created[0].TaxRate, "renews with the product's tax")
	assert.Zero(t, e.created[0].SetupFee)
	require.Len(t, e.domCreated, 2)
	assert.EqualValues(t, 150_000, e.domCreated[0].RecurringAmount)
	assert.Nil(t, e.domCreated[0].TaxRate)
}

func TestAdminCreateOrderAppliesOverridesToRenewals(t *testing.T) {
	e, _ := adminEnv()
	svc := orders.New(e.deps)
	_, err := svc.AdminCreateOrder(context.Background(), 1, orders.AdminOrderRequest{
		ClientID: 7, TaxExempt: true, ApplyToRenewals: true,
		Items: []orders.AdminOrderItemRequest{
			adminItem(productItem(), rupiah(30_000)),
			adminItem(orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.id", DomainYears: 2}, rupiah(100_000)),
		},
	})
	require.NoError(t, err)

	require.NoError(t, svc.ActivateOrder(context.Background(), 100))
	require.Len(t, e.created, 1)
	assert.EqualValues(t, 30_000, e.created[0].RecurringAmount)
	assert.Equal(t, new(float64), e.created[0].TaxRate)
	require.Len(t, e.domCreated, 1)
	assert.EqualValues(t, 50_000, e.domCreated[0].RecurringAmount, "domains renew one year at a time")
	assert.Equal(t, new(float64), e.domCreated[0].TaxRate)
}

func TestAdminCreateOrderDomainWithoutRenewPrice(t *testing.T) {
	e, _ := adminEnv()
	e.tldPricing.GetByTLDFn = func(_ context.Context, tld string) (*domain.TLDPricing, error) {
		return &domain.TLDPricing{TLD: tld, Active: true, MinYears: 1, MaxYears: 2,
			RegisterPrices: map[string]int64{"2": 300_000}}, nil
	}
	svc := orders.New(e.deps)
	_, err := svc.AdminCreateOrder(context.Background(), 1, orders.AdminOrderRequest{
		ClientID: 7,
		Items: []orders.AdminOrderItemRequest{
			adminItem(orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.id", DomainYears: 2}, rupiah(0)),
		},
	})
	require.NoError(t, err)
	assert.Empty(t, e.invoices.Notified, "a Rp0 invoice is settled, not emailed")
	require.NoError(t, svc.ActivateOrder(context.Background(), 100))
	require.Len(t, e.domCreated, 1)
	assert.EqualValues(t, 150_000, e.domCreated[0].RecurringAmount, "a free first term must not make renewals free")
}

func TestAdminQuoteOrder(t *testing.T) {
	e, _ := adminEnv()
	e.orderRepo.CreateFn = func(context.Context, *domain.Order, []domain.OrderItem) error {
		t.Error("a quote must not store an order")
		return nil
	}
	product := e.products.GetByIDFn
	e.products.GetByIDFn = func(ctx context.Context, id int64) (*domain.Product, error) {
		p, err := product(ctx, id)
		if p != nil {
			p.Hidden = true
			p.TaxRate = new(float64)
		}
		return p, err
	}
	e.products.GetPricingFn = func(_ context.Context, id int64, cycle domain.BillingCycle) (*domain.ProductPricing, error) {
		return &domain.ProductPricing{ProductID: id, Cycle: cycle, Price: 50_000, SetupFee: 10_000}, nil
	}
	oneTime := productItem()
	oneTime.Cycle = "one_time"

	in := orders.AdminOrderRequest{ClientID: 7, Items: []orders.AdminOrderItemRequest{
		adminItem(productItem(), rupiah(30_000)),
		adminItem(oneTime, nil),
		adminItem(orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.com"}, rupiah(100_000)),
	}}
	quote, err := orders.New(e.deps).AdminQuoteOrder(context.Background(), in)
	require.NoError(t, err)
	assert.EqualValues(t, 190_000, quote.Subtotal)
	assert.EqualValues(t, 11_000, quote.TaxTotal, "only the domain is taxed")
	assert.EqualValues(t, 201_000, quote.Total)
	require.Len(t, quote.Items, 3)
	assert.EqualValues(t, 60_000, quote.Items[0].NormalAmount)
	assert.EqualValues(t, 30_000, quote.Items[0].Amount)
	assert.EqualValues(t, 50_000, *quote.Items[0].RenewalAmount)
	assert.Nil(t, quote.Items[1].RenewalAmount, "a one-time product never renews")
	assert.InDelta(t, 11, quote.Items[2].TaxRate, 0)
	assert.EqualValues(t, 150_000, *quote.Items[2].RenewalAmount)

	in.ApplyToRenewals = true
	quote, err = orders.New(e.deps).AdminQuoteOrder(context.Background(), in)
	require.NoError(t, err)
	assert.EqualValues(t, 30_000, *quote.Items[0].RenewalAmount)
	assert.EqualValues(t, 100_000, *quote.Items[2].RenewalAmount)
}

func TestAdminOrderRejections(t *testing.T) {
	valid := func() orders.AdminOrderRequest {
		return orders.AdminOrderRequest{ClientID: 7, Items: []orders.AdminOrderItemRequest{adminItem(productItem(), nil)}}
	}
	for name, tt := range map[string]struct {
		setup func(e *testEnv, in *orders.AdminOrderRequest)
		code  apperr.Code
	}{
		"no client": {func(_ *testEnv, in *orders.AdminOrderRequest) { in.ClientID = 0 }, apperr.CodeValidation},
		"negative price": {func(_ *testEnv, in *orders.AdminOrderRequest) {
			in.Items[0].PriceOverride = rupiah(-1)
		}, apperr.CodeValidation},
		"unknown client": {func(e *testEnv, _ *orders.AdminOrderRequest) {
			e.clients.GetByIDFn = func(context.Context, int64) (*domain.Client, error) { return nil, nil }
		}, apperr.CodeNotFound},
		"client lookup fails": {func(e *testEnv, _ *orders.AdminOrderRequest) {
			e.clients.GetByIDFn = func(context.Context, int64) (*domain.Client, error) { return nil, apperr.Internal(errBoom) }
		}, apperr.CodeInternal},
		"unpriced cycle": {func(_ *testEnv, in *orders.AdminOrderRequest) { in.Items[0].Cycle = "annually" }, apperr.CodeValidation},
		"domain for a client without an address": {func(e *testEnv, in *orders.AdminOrderRequest) {
			e.clients.GetByIDFn = func(_ context.Context, id int64) (*domain.Client, error) { return &domain.Client{ID: id}, nil }
			in.Items[0].OrderItemRequest = orders.OrderItemRequest{ItemType: "domain_register", Domain: "toko.com"}
		}, apperr.CodeValidation},
		"tax settings unreadable": {func(e *testEnv, _ *orders.AdminOrderRequest) {
			e.settings.GetBoolFn = func(context.Context, string, bool) (bool, error) { return false, errBoom }
		}, apperr.CodeInternal},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := adminEnv()
			in := valid()
			tt.setup(e, &in)
			svc := orders.New(e.deps)
			_, err := svc.AdminCreateOrder(context.Background(), 1, in)
			assert.Equal(t, tt.code, apperr.From(err).Code)
			_, err = svc.AdminQuoteOrder(context.Background(), in)
			assert.Equal(t, tt.code, apperr.From(err).Code)
			assert.Empty(t, e.invoices.Notified)
		})
	}

	e, _ := adminEnv()
	e.orderRepo.NextNumberFn = func(context.Context, string) (int64, error) { return 0, apperr.Internal(errBoom) }
	_, err := orders.New(e.deps).AdminCreateOrder(context.Background(), 1, valid())
	assert.Equal(t, apperr.CodeInternal, apperr.From(err).Code)
}

func TestActivateOrderCorruptOptions(t *testing.T) {
	e := newFixture()
	item := hostingItem(200, 10)
	item.Options = json.RawMessage(`{"recurring_price":"x"}`)
	activationEnv(e, []domain.OrderItem{item}, map[int64]*domain.Product{10: cpanelProduct()})
	require.Error(t, orders.New(e.deps).ActivateOrder(context.Background(), 100),
		"a price that cannot be read must not fall back to another one")
	assert.Empty(t, e.created)
}

func TestHandlerAdminOrder(t *testing.T) {
	const body = `{"client_id":7,"tax_exempt":true,"items":[{"item_type":"product","product_id":10,"cycle":"monthly","price_override":0}]}`
	check := func(in orders.AdminOrderRequest) {
		assert.EqualValues(t, 7, in.ClientID)
		assert.True(t, in.TaxExempt)
		require.Len(t, in.Items, 1)
		assert.EqualValues(t, 10, in.Items[0].ProductID)
		assert.Equal(t, rupiah(0), in.Items[0].PriceOverride, "0 is a price, not a missing one")
	}
	svc := &fakeSvc{
		AdminCreateFn: func(_ context.Context, actor int64, in orders.AdminOrderRequest) (*orders.CheckoutResponse, error) {
			assert.EqualValues(t, 1, actor)
			check(in)
			return &orders.CheckoutResponse{}, nil
		},
		AdminQuoteFn: func(_ context.Context, in orders.AdminOrderRequest) (*orders.OrderQuote, error) {
			check(in)
			return &orders.OrderQuote{}, nil
		},
	}
	post := func(svc *fakeSvc, mw *fakeMW, path, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/orders"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := newApp(svc, mw).Test(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	admin := &fakeMW{identity: adminIdentity()}
	assert.Equal(t, 201, post(svc, admin, "", body))
	assert.Equal(t, 200, post(svc, admin, "/quote", body))

	failing := &fakeSvc{
		AdminCreateFn: func(context.Context, int64, orders.AdminOrderRequest) (*orders.CheckoutResponse, error) {
			return nil, apperr.NotFound("client")
		},
		AdminQuoteFn: func(context.Context, orders.AdminOrderRequest) (*orders.OrderQuote, error) {
			return nil, apperr.NotFound("client")
		},
	}
	for _, path := range []string{"", "/quote"} {
		assert.Equal(t, 422, post(svc, admin, path, `{`))
		assert.Equal(t, 404, post(failing, admin, path, body))
		assert.Equal(t, 403, post(svc, &fakeMW{identity: clientIdentity()}, path, body), "clients cannot price their own order")
	}
}

// A client's checkout must never be able to set its own price or tax.
func TestCheckoutIgnoresAdminFields(t *testing.T) {
	var in orders.CreateOrderRequest
	require.NoError(t, json.Unmarshal([]byte(`{"tax_exempt":true,"apply_to_renewals":true,
		"items":[{"item_type":"product","product_id":10,"cycle":"monthly","price_override":1}]}`), &in))
	e, billed := adminEnv()
	res, err := orders.New(e.deps).CreateOrder(context.Background(), 7, "ip", in)
	require.NoError(t, err)
	assert.EqualValues(t, 60_000, res.Order.Subtotal)
	assert.EqualValues(t, 6_600, res.Order.TaxTotal)
	assert.EqualValues(t, 60_000, billed.Items[0].Amount)
}

func TestCreateOrderPerProductTaxRate(t *testing.T) {
	e, billed := adminEnv()
	product := e.products.GetByIDFn
	e.products.GetByIDFn = func(ctx context.Context, id int64) (*domain.Product, error) {
		p, err := product(ctx, id)
		if p != nil {
			p.TaxRate = new(float64)
		}
		return p, err
	}
	res, err := orders.New(e.deps).CreateOrder(context.Background(), 7, "ip", orders.CreateOrderRequest{
		Items: []orders.OrderItemRequest{productItem(), {ItemType: "domain_register", Domain: "toko.com"}},
	})
	require.NoError(t, err)
	assert.EqualValues(t, 16_500, res.Order.TaxTotal, "only the domain is taxed")
	assert.Equal(t, new(float64), billed.Items[0].TaxRate)
	assert.Nil(t, billed.Items[1].TaxRate)
}
