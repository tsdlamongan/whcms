package install

import (
	"context"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/httpx"

	"github.com/gofiber/fiber/v3"
)

// ServiceAPI is the use-case surface the handler consumes (implemented by
// *Service; mocked in handler tests).
type ServiceAPI interface {
	Status(ctx context.Context) (*StatusResponse, error)
	CreateAdmin(ctx context.Context, in CreateAdminRequest) (*domain.User, error)
	SaveSettings(ctx context.Context, actorUserID int64, in SiteSettingsRequest) error
}

// Compile-time check.
var _ ServiceAPI = (*Service)(nil)

// Middlewares is the auth surface the handler needs; satisfied by
// *transporthttp.Middleware.
type Middlewares interface {
	RequireAuth() fiber.Handler
	RequireRole(roles ...string) fiber.Handler
}

// Handler exposes the install HTTP endpoints. Status and first-admin creation
// are public (there is nobody to authenticate yet); CreateAdmin re-checks
// ExistsAnyAdmin on every call. Everything after that needs the new admin.
type Handler struct {
	svc ServiceAPI
	mw  Middlewares
}

// NewHandler builds a Handler.
func NewHandler(svc ServiceAPI, mw Middlewares) *Handler {
	return &Handler{svc: svc, mw: mw}
}

// RegisterRoutes mounts the app-level install routes on r (the /api/v1
// group):
//
//	GET  /install/status     public
//	POST /install/admin      public (rejects with CONFLICT once installed)
//	POST /install/settings   admin
func (h *Handler) RegisterRoutes(r fiber.Router) {
	grp := r.Group("/install")
	grp.Get("/status", h.status)
	grp.Post("/admin", h.createAdmin)
	grp.Post("/settings", h.mw.RequireAuth(), h.mw.RequireRole("admin"), h.saveSettings)
}

func (h *Handler) status(c fiber.Ctx) error {
	resp, err := h.svc.Status(c.Context())
	if err != nil {
		return err
	}
	return httpx.OK(c, resp)
}

func (h *Handler) createAdmin(c fiber.Ctx) error {
	var in CreateAdminRequest
	if err := c.Bind().Body(&in); err != nil {
		return apperr.Validation("invalid request body")
	}
	user, err := h.svc.CreateAdmin(c.Context(), in)
	if err != nil {
		return err
	}
	return httpx.Created(c, fiber.Map{"id": user.ID, "email": user.Email})
}

func (h *Handler) saveSettings(c fiber.Ctx) error {
	var in SiteSettingsRequest
	if err := c.Bind().Body(&in); err != nil {
		return apperr.Validation("invalid request body")
	}
	if err := h.svc.SaveSettings(c.Context(), httpx.MustIdentity(c).UserID, in); err != nil {
		return err
	}
	return httpx.OK(c, fiber.Map{"ok": true})
}
