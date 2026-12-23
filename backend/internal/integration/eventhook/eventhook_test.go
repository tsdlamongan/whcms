package eventhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/jobs"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newHook(url string) (*Hook, *mocks.MockEnqueuer, *mocks.MockIntegrationLogger) {
	queue, log := &mocks.MockEnqueuer{}, &mocks.MockIntegrationLogger{}
	return &Hook{
		AuditRepo: &mocks.MockAuditRepo{
			CreateFn: func(_ context.Context, a *domain.AuditLog) error { a.ID = 7; return nil },
			GetByIDFn: func(_ context.Context, id int64) (*domain.AuditLog, error) {
				return &domain.AuditLog{ID: id, Action: "invoice.paid", Entity: "invoice", EntityID: 42,
					Before: json.RawMessage(`{"status":"unpaid"}`), After: json.RawMessage(`{"status":"paid"}`)}, nil
			},
		},
		URL: url, Secret: "s3cret", Queue: queue, Log: log,
		Clock: &mocks.MockClock{FixedTime: time.Unix(1700000000, 0)},
	}, queue, log
}

func TestCreateQueuesPublicEventsOnly(t *testing.T) {
	h, queue, _ := newHook("https://example.test/hook")
	ctx := context.Background()

	require.NoError(t, h.Create(ctx, &domain.AuditLog{Action: "auth.login_failed"}))
	assert.Empty(t, queue.Tasks)

	require.NoError(t, h.Create(ctx, &domain.AuditLog{Action: "invoice.paid"}))
	require.Len(t, queue.Tasks, 1)
	assert.Equal(t, jobs.TypeEventDeliver, queue.Tasks[0].TaskType)
	assert.Equal(t, jobs.EventDeliverPayload{AuditLogID: 7}, queue.Tasks[0].Payload)

	queue.EnqueueFn = func(context.Context, string, any, ...ports.JobOption) error { return errors.New("redis down") }
	assert.ErrorContains(t, h.Create(ctx, &domain.AuditLog{Action: "invoice.paid"}), "redis down")

	h.AuditRepo = &mocks.MockAuditRepo{CreateFn: func(context.Context, *domain.AuditLog) error { return errors.New("db down") }}
	assert.ErrorContains(t, h.Create(ctx, &domain.AuditLog{Action: "invoice.paid"}), "db down")
}

func TestNoURLMeansNoWebhook(t *testing.T) {
	h, queue, log := newHook("")
	require.NoError(t, h.Create(context.Background(), &domain.AuditLog{Action: "invoice.paid"}))
	require.NoError(t, h.Deliver(context.Background(), 7))
	assert.Empty(t, queue.Tasks)
	assert.Empty(t, log.Calls)
}

func TestDeliverSignsTheBody(t *testing.T) {
	var body []byte
	var header http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		header = r.Header
	}))
	defer srv.Close()

	h, _, log := newHook(srv.URL)
	require.NoError(t, h.Deliver(context.Background(), 7))

	assert.JSONEq(t, `{"id":7,"event":"invoice.paid","entity":"invoice","entity_id":42,
		"data":{"status":"paid"},"created_at":"0001-01-01T00:00:00Z"}`, string(body))
	assert.Equal(t, "invoice.paid", header.Get("X-WHCMS-Event"))
	assert.Equal(t, "1700000000", header.Get("X-WHCMS-Timestamp"))
	assert.Equal(t, sign("s3cret", "1700000000", body), header.Get("X-WHCMS-Signature"))
	require.Len(t, log.Calls, 1)
	assert.True(t, log.Calls[0].Success)
}

// The value was computed with `printf '1700000000.{}' | openssl dgst -sha256 -hmac s3cret`.
func TestSignMatchesOpenSSL(t *testing.T) {
	assert.Equal(t, "97926816e98fbb41ccb1673225ff29a2f35369099990e1b1561651e7bd097ebf", sign("s3cret", "1700000000", []byte("{}")))
}

func TestDeliverFailsUnlessTheReceiverAccepts(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusBadRequest, http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", status)
		}))
		h, _, log := newHook(srv.URL)
		err := h.Deliver(context.Background(), 7)
		srv.Close()
		require.Error(t, err)
		assert.Equal(t, apperr.CodeExternal, apperr.From(err).Code)
		require.Len(t, log.Calls, 1)
		assert.Equal(t, status, log.Calls[0].StatusCode)
		assert.False(t, log.Calls[0].Success)
	}

	h, _, log := newHook("http://127.0.0.1:1")
	require.Error(t, h.Deliver(context.Background(), 7))
	assert.NotEmpty(t, log.Calls[0].Error)
}

func TestDeliverWithoutAuditRow(t *testing.T) {
	h, _, log := newHook("http://127.0.0.1:1")
	h.AuditRepo = &mocks.MockAuditRepo{}
	assert.Equal(t, apperr.CodeNotFound, apperr.From(h.Deliver(context.Background(), 7)).Code)
	assert.Empty(t, log.Calls)
}
