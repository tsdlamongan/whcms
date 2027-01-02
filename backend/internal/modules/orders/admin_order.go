package orders

import (
	"context"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
)

// AdminCreateOrder places an order for a client. Unlike a checkout it may sell
// hidden products and charge other prices, and it skips the CAPTCHA, email
// verification and fraud checks. The client is emailed the invoice when there
// is something to pay.
func (s *Service) AdminCreateOrder(ctx context.Context, actorUserID int64, in AdminOrderRequest) (*CheckoutResponse, error) {
	client, plans, err := s.adminPlans(ctx, in)
	if err != nil {
		return nil, err
	}
	now := s.d.Clock.Now().UTC()
	price, err := s.priceOrder(ctx, plans, "", now)
	if err != nil {
		return nil, err
	}
	var overrides []map[string]any
	for _, p := range plans {
		if charged := p.unit + p.setup; charged != p.normal {
			overrides = append(overrides, map[string]any{"item": p.desc, "normal": p.normal, "charged": charged})
		}
	}
	res, err := s.place(ctx, placement{
		client: client, actorUserID: actorUserID, plans: plans, price: price, notes: in.Notes, now: now,
		audit: map[string]any{
			"client_id": client.ID, "price_overrides": overrides,
			"tax_exempt": in.TaxExempt, "apply_to_renewals": in.ApplyToRenewals,
		},
	})
	if err != nil {
		return nil, err
	}
	if res.Invoice.Status == domain.InvoiceUnpaid {
		s.d.Invoices.NotifyInvoiceCreated(ctx, res.Invoice)
	}
	return res, nil
}

// AdminQuoteOrder prices an admin order without storing anything.
func (s *Service) AdminQuoteOrder(ctx context.Context, in AdminOrderRequest) (*OrderQuote, error) {
	_, plans, err := s.adminPlans(ctx, in)
	if err != nil {
		return nil, err
	}
	price, err := s.priceOrder(ctx, plans, "", s.d.Clock.Now().UTC())
	if err != nil {
		return nil, err
	}
	quote := &OrderQuote{
		Items: make([]OrderQuoteItem, len(plans)), Subtotal: price.subtotal,
		TaxTotal: price.tax, TaxInclusive: price.inclusive, Total: price.total,
	}
	for i, p := range plans {
		quote.Items[i] = OrderQuoteItem{
			Description: p.desc, NormalAmount: p.normal, Amount: p.unit + p.setup,
			TaxRate: price.lines[i].Rate, RenewalAmount: p.renewal(),
		}
	}
	return quote, nil
}

// adminPlans validates an admin order and applies its price and tax overrides.
func (s *Service) adminPlans(ctx context.Context, in AdminOrderRequest) (*domain.Client, []itemPlan, error) {
	if err := s.val.Struct(in); err != nil {
		return nil, nil, err
	}
	client, err := s.d.Clients.GetByID(ctx, in.ClientID)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, apperr.NotFound("client")
	}
	items := make([]OrderItemRequest, len(in.Items))
	for i, it := range in.Items {
		items[i] = it.OrderItemRequest
	}
	plans, err := s.buildPlans(ctx, items, true)
	if err != nil {
		return nil, nil, err
	}
	if requiresRegistrantContact(plans) && !client.HasRegistrantAddress() {
		return nil, nil, apperr.Validation(
			"the client's profile is missing details (address, city, province, postal code, phone) "+
				"required to register or transfer a domain",
			apperr.FieldError{Field: "client_id", Message: "incomplete profile"},
		)
	}
	for i := range plans {
		p := &plans[i]
		p.normal = p.unit + p.setup
		if amount := in.Items[i].PriceOverride; amount != nil {
			p.overridePrice(*amount, in.ApplyToRenewals)
		}
		if in.TaxExempt {
			p.taxRate = new(float64)
			if in.ApplyToRenewals {
				p.opts.RenewTaxRate = p.taxRate
			}
		}
	}
	return client, plans, nil
}

// overridePrice makes the line cost amount, setup fee included. Renewals keep
// the normal price unless renew is set.
func (p *itemPlan) overridePrice(amount int64, renew bool) {
	years := int64(max(p.years, 1))
	switch {
	case p.itemType == domain.ItemProduct && renew:
		p.opts.RecurringPrice = nil // renew at unit_price, the overridden amount
	case p.itemType == domain.ItemProduct:
		// A promotion has already set the normal price to renew at.
		if p.opts.RecurringPrice == nil {
			normal := p.unit
			p.opts.RecurringPrice = &normal
		}
	case renew:
		p.opts.DomainRenewPerYear = amount / years
	case p.opts.DomainRenewPerYear == 0:
		// No renew price configured: activation would derive it from the
		// overridden amount, so freeze the normal one here.
		p.opts.DomainRenewPerYear = p.unit / years
	}
	p.unit, p.setup = amount, 0
}

// renewal returns what activation will set as the recurring amount; nil for a
// line that never renews.
func (p *itemPlan) renewal() *int64 {
	switch {
	case p.cycle == domain.CycleOneTime:
		return nil
	case p.opts.RecurringPrice != nil:
		return p.opts.RecurringPrice
	case p.itemType == domain.ItemProduct:
		return &p.unit
	default:
		return &p.opts.DomainRenewPerYear
	}
}
