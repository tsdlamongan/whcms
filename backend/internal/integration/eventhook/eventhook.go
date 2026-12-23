// Package eventhook sends selected audit log entries to the operator's own
// endpoint (EVENT_WEBHOOK_URL) as signed JSON webhooks.
package eventhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/jobs"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
)

// events maps audit actions to public event names (docs/PLUGINS.md "Events").
// Receivers depend on the names: add, never rename.
var events = map[string]string{
	"auth.register":            "client.registered",
	"client.create":            "client.created",
	"order.create":             "order.created",
	"invoice.create":           "invoice.created",
	"invoice.paid":             "invoice.paid",
	"invoice.cancel":           "invoice.cancelled",
	"invoice.refund":           "invoice.refunded",
	"service.provision_create": "service.activated",
	"service.renew":            "service.renewed",
	"service.suspend":          "service.suspended",
	"service.unsuspend":        "service.unsuspended",
	"service.terminate":        "service.terminated",
	"domain.register":          "domain.registered",
	"domain.renew":             "domain.renewed",
	"domain.status":            "domain.status_changed",
	"ticket.create":            "ticket.created",
	"ticket.reply":             "ticket.replied",
}

// Hook wraps the audit repository: writing an entry that is a public event also
// queues its delivery.
type Hook struct {
	ports.AuditRepo
	URL, Secret string
	Queue       ports.Enqueuer
	Log         ports.IntegrationLogger
	Clock       ports.Clock
}

// client never follows redirects: following a 301/302 would turn the POST into a GET and lose the event.
var client = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type payload struct {
	ID        int64           `json:"id"`
	Event     string          `json:"event"`
	Entity    string          `json:"entity"`
	EntityID  int64           `json:"entity_id"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
}

// Create stores the entry and queues its webhook.
func (h *Hook) Create(ctx context.Context, a *domain.AuditLog) error {
	if err := h.AuditRepo.Create(ctx, a); err != nil {
		return err
	}
	if h.URL == "" || events[a.Action] == "" {
		return nil
	}
	if err := h.Queue.Enqueue(ctx, jobs.TypeEventDeliver,
		jobs.EventDeliverPayload{AuditLogID: a.ID}, ports.WithQueue("low")); err != nil {
		return fmt.Errorf("event webhook not queued: %w", err)
	}
	return nil
}

// Deliver posts one audit entry. NOT_FOUND means the transaction that wrote it
// is still open or was rolled back.
func (h *Hook) Deliver(ctx context.Context, auditLogID int64) error {
	if h.URL == "" {
		return nil
	}
	a, err := h.GetByID(ctx, auditLogID)
	if err != nil {
		return err
	}
	event := events[a.Action]
	body, err := json.Marshal(payload{
		ID: a.ID, Event: event, Entity: a.Entity, EntityID: a.EntityID, Data: a.After, CreatedAt: a.CreatedAt.UTC(),
	})
	if err != nil {
		return apperr.Internal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return apperr.Internal(err)
	}
	start := h.Clock.Now()
	ts := strconv.FormatInt(start.Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WHCMS-Event", event)
	req.Header.Set("X-WHCMS-Timestamp", ts)
	req.Header.Set("X-WHCMS-Signature", sign(h.Secret, ts, body))

	call := ports.IntegrationCall{
		Provider: "event_webhook", Endpoint: h.URL, Method: http.MethodPost,
		Request: map[string]any{"id": a.ID, "event": event},
	}
	res, err := client.Do(req)
	if err == nil {
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
		call.StatusCode = res.StatusCode
		if res.StatusCode < 200 || res.StatusCode > 299 {
			err = fmt.Errorf("receiver answered HTTP %d", res.StatusCode)
		}
	}
	call.Success = err == nil
	call.LatencyMS = h.Clock.Now().Sub(start).Milliseconds()
	if err != nil {
		call.Error = err.Error()
	}
	h.Log.Log(ctx, call)
	if err != nil {
		return apperr.External("event webhook", err)
	}
	return nil
}

func sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
