package catalog

import (
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/httpx"

	"github.com/gofiber/fiber/v3"
)

// Admin: price schedules

// AdminListSchedules lists price schedules, latest start first.
func (h *Handler) AdminListSchedules(c fiber.Ctx) error {
	page, params := listParams(c)
	rows, total, err := h.svc.ListSchedules(c.Context(), params)
	if err != nil {
		return err
	}
	return httpx.OK(c, rows, page.Meta(total))
}

// AdminPriceTargets lists every price that can be scheduled.
func (h *Handler) AdminPriceTargets(c fiber.Ctx) error {
	targets, err := h.svc.PriceTargets(c.Context())
	if err != nil {
		return err
	}
	return httpx.OK(c, targets)
}

// AdminScheduledPromos lists the prices of running and coming promotions, for
// the pages where staff edit normal prices.
func (h *Handler) AdminScheduledPromos(c fiber.Ctx) error {
	promos, err := h.svc.ScheduledPromos(c.Context())
	if err != nil {
		return err
	}
	return httpx.OK(c, promos)
}

// AdminGetSchedule returns one price schedule with its items.
func (h *Handler) AdminGetSchedule(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	ps, err := h.svc.GetSchedule(c.Context(), id)
	if err != nil {
		return err
	}
	return httpx.OK(c, ps)
}

// AdminCreateSchedule creates a price schedule.
func (h *Handler) AdminCreateSchedule(c fiber.Ctx) error {
	var in PriceScheduleInput
	if err := c.Bind().Body(&in); err != nil {
		return apperr.Validation("invalid request body")
	}
	actor := httpx.MustIdentity(c)
	ps, err := h.svc.CreateSchedule(c.Context(), actor.UserID, in)
	if err != nil {
		return err
	}
	return httpx.Created(c, ps)
}

// AdminUpdateSchedule replaces a price schedule.
func (h *Handler) AdminUpdateSchedule(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	var in PriceScheduleInput
	if err := c.Bind().Body(&in); err != nil {
		return apperr.Validation("invalid request body")
	}
	actor := httpx.MustIdentity(c)
	ps, err := h.svc.UpdateSchedule(c.Context(), actor.UserID, id, in)
	if err != nil {
		return err
	}
	return httpx.OK(c, ps)
}

// AdminDeleteSchedule removes a price schedule.
func (h *Handler) AdminDeleteSchedule(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	actor := httpx.MustIdentity(c)
	if err := h.svc.DeleteSchedule(c.Context(), actor.UserID, id); err != nil {
		return err
	}
	return httpx.NoContent(c)
}
