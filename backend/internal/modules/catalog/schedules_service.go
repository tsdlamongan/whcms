package catalog

import (
	"context"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
)

// ScheduleStore persists price schedules (implemented by *Repo).
type ScheduleStore interface {
	ports.PromoPriceSource
	ListSchedules(ctx context.Context, p ports.ListParams) ([]domain.PriceSchedule, int64, error)
	GetSchedule(ctx context.Context, id int64) (*domain.PriceSchedule, error)
	CreateSchedule(ctx context.Context, s *domain.PriceSchedule) error
	UpdateSchedule(ctx context.Context, s *domain.PriceSchedule) error
	DeleteSchedule(ctx context.Context, id int64) error
	ListPriceTargets(ctx context.Context) (*PriceTargets, error)
	ListScheduledPromos(ctx context.Context, at time.Time) ([]domain.ScheduledPromo, error)
	ApplyDueSchedules(ctx context.Context, now time.Time) ([]domain.PriceSchedule, error)
}

func (s *Service) scheduleResponse(ps domain.PriceSchedule) PriceScheduleResponse {
	return PriceScheduleResponse{PriceSchedule: ps, Status: ps.Status(s.d.Clock.Now())}
}

// ListSchedules lists price schedules without their items.
func (s *Service) ListSchedules(ctx context.Context, p ports.ListParams) ([]PriceScheduleResponse, int64, error) {
	rows, total, err := s.d.Schedules.ListSchedules(ctx, p)
	if err != nil {
		return nil, 0, wrap(err)
	}
	out := make([]PriceScheduleResponse, len(rows))
	for i, ps := range rows {
		out[i] = s.scheduleResponse(ps)
	}
	return out, total, nil
}

// GetSchedule returns one price schedule with its items.
func (s *Service) GetSchedule(ctx context.Context, id int64) (*PriceScheduleResponse, error) {
	ps, err := s.d.Schedules.GetSchedule(ctx, id)
	if err != nil {
		return nil, wrap(err)
	}
	res := s.scheduleResponse(*ps)
	return &res, nil
}

// PriceTargets lists every price that can be scheduled.
func (s *Service) PriceTargets(ctx context.Context) (*PriceTargets, error) {
	t, err := s.d.Schedules.ListPriceTargets(ctx)
	return t, wrap(err)
}

// ScheduledPromos lists every price of the promotions that are running or still
// to come.
func (s *Service) ScheduledPromos(ctx context.Context) ([]domain.ScheduledPromo, error) {
	promos, err := s.d.Schedules.ListScheduledPromos(ctx, s.d.Clock.Now())
	return promos, wrap(err)
}

func (s *Service) scheduleFromInput(in PriceScheduleInput) (*domain.PriceSchedule, error) {
	if err := s.val.Struct(in); err != nil {
		return nil, err
	}
	if in.EndsAt != nil && !in.EndsAt.After(in.StartsAt) {
		return nil, apperr.Validation("the end must be after the start",
			apperr.FieldError{Field: "ends_at", Message: "must be after starts_at"})
	}
	ps := &domain.PriceSchedule{
		Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt, ApplyToRenewals: in.ApplyToRenewals,
		Items: make([]domain.PriceScheduleItem, len(in.Items)),
	}
	for i, it := range in.Items {
		// A service that renews at Rp0 is never invoiced again.
		if in.EndsAt != nil && in.ApplyToRenewals && it.Cycle != nil && *it.Cycle != domain.CycleOneTime && *it.Price == 0 {
			return nil, apperr.Validation("a free price cannot be kept on renewals: the service would never be invoiced again",
				apperr.FieldError{Field: "apply_to_renewals", Message: "must be off while a product price is 0"})
		}
		ps.Items[i] = domain.PriceScheduleItem{
			ProductID: it.ProductID, Cycle: it.Cycle,
			TLDPricingID: it.TLDPricingID, Years: it.Years, Price: *it.Price,
		}
	}
	return ps, nil
}

// CreateSchedule creates a price schedule.
func (s *Service) CreateSchedule(ctx context.Context, actorUserID int64, in PriceScheduleInput) (*PriceScheduleResponse, error) {
	ps, err := s.scheduleFromInput(in)
	if err != nil {
		return nil, err
	}
	if ps.EndsAt != nil && !ps.EndsAt.After(s.d.Clock.Now()) {
		return nil, apperr.Validation("the end must be in the future",
			apperr.FieldError{Field: "ends_at", Message: "must be in the future"})
	}
	if err := s.d.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		return s.d.Schedules.CreateSchedule(txCtx, ps)
	}); err != nil {
		return nil, wrap(err)
	}
	s.d.Audit.Log(ctx, actorUserID, "catalog.price_schedule.create", "price_schedule", ps.ID, nil, ps)
	res := s.scheduleResponse(*ps)
	return &res, nil
}

// UpdateSchedule replaces a price schedule. A running promotion may be changed
// too: new orders use the new prices at once.
func (s *Service) UpdateSchedule(ctx context.Context, actorUserID, id int64, in PriceScheduleInput) (*PriceScheduleResponse, error) {
	ps, err := s.scheduleFromInput(in)
	if err != nil {
		return nil, err
	}
	ps.ID = id
	before, err := s.d.Schedules.GetSchedule(ctx, id)
	if err != nil {
		return nil, wrap(err)
	}
	if err := s.d.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		return s.d.Schedules.UpdateSchedule(txCtx, ps)
	}); err != nil {
		return nil, wrap(err)
	}
	s.d.Audit.Log(ctx, actorUserID, "catalog.price_schedule.update", "price_schedule", id, before, ps)
	res := s.scheduleResponse(*ps)
	return &res, nil
}

// DeleteSchedule removes a price schedule. A running promotion ends at once;
// prices that were already applied stay.
func (s *Service) DeleteSchedule(ctx context.Context, actorUserID, id int64) error {
	before, err := s.d.Schedules.GetSchedule(ctx, id)
	if err != nil {
		return wrap(err)
	}
	if err := s.d.Schedules.DeleteSchedule(ctx, id); err != nil {
		return wrap(err)
	}
	s.d.Audit.Log(ctx, actorUserID, "catalog.price_schedule.delete", "price_schedule", id, before, nil)
	return nil
}

// ApplyDueSchedules writes the permanent price changes that are due into the
// normal prices (worker cron). Safe to run again: each is applied once.
func (s *Service) ApplyDueSchedules(ctx context.Context) (int, error) {
	var applied []domain.PriceSchedule
	if err := s.d.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		var err error
		applied, err = s.d.Schedules.ApplyDueSchedules(txCtx, s.d.Clock.Now().UTC())
		return err
	}); err != nil {
		return 0, wrap(err)
	}
	for i := range applied {
		s.d.Audit.Log(ctx, 0, "catalog.price_schedule.apply", "price_schedule", applied[i].ID, nil, &applied[i])
	}
	if len(applied) > 0 {
		s.invalidateCatalogCache(ctx)
	}
	return len(applied), nil
}

// applyPromos puts the promotional prices running now on the products.
func (s *Service) applyPromos(ctx context.Context, products ...[]PublicProduct) error {
	promos, err := s.d.Schedules.ActivePromos(ctx, s.d.Clock.Now())
	if err != nil {
		return wrap(err)
	}
	for _, list := range products {
		for i := range list {
			for j := range list[i].Pricing {
				p := &list[i].Pricing[j]
				if promo := promos.ForProduct(list[i].ID, p.Cycle); promo != nil {
					regular := p.Price
					p.Price, p.RegularPrice = promo.Price, &regular
					p.PromoEndsAt, p.PromoRenews = &promo.EndsAt, promo.Renews
				}
			}
		}
	}
	return nil
}
