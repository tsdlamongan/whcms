package composition

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

// installedGateway takes new payments only while the plugin is installed. Payments
// already started are still checked after an uninstall, or their money would be lost.
type installedGateway struct {
	plugin.PaymentGateway
	installed func(ctx context.Context) (bool, error)
}

func (g installedGateway) GetPaymentMethods(ctx context.Context, amount int64) ([]plugin.PaymentMethod, error) {
	if ok, err := g.installed(ctx); err != nil || !ok {
		return nil, err
	}
	return g.PaymentGateway.GetPaymentMethods(ctx, amount)
}

func (g installedGateway) CreateTransaction(ctx context.Context, req plugin.CreateTxRequest) (*plugin.CreateTxResult, error) {
	ok, err := g.installed(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.Conflict("this payment method is no longer available")
	}
	return g.PaymentGateway.CreateTransaction(ctx, req)
}

// secretMask removes the values of a plugin's Secret fields from everything the
// plugin logs, whatever name it logs them under.
type secretMask struct {
	plugin.IntegrationLogger
	fields []plugin.Field
	config func(ctx context.Context) (plugin.Values, error)
}

func (m secretMask) Log(ctx context.Context, call plugin.IntegrationCall) {
	values, err := m.config(ctx)
	if err != nil {
		call.Endpoint, call.Request, call.Response = "", nil, nil
		call.Error = "details left out: the plugin settings could not be read"
		m.IntegrationLogger.Log(ctx, call)
		return
	}
	var pairs []string
	hide := func(s string) {
		quoted, _ := json.Marshal(s) // a string always marshals
		for _, form := range []string{s, string(quoted[1 : len(quoted)-1]), url.QueryEscape(s)} {
			pairs = append(pairs, form, "[REDACTED]")
		}
	}
	for _, f := range m.fields {
		v := strings.TrimSpace(values[f.Key])
		if !f.Secret || v == "" {
			continue
		}
		hide(v)
		for _, line := range strings.Split(v, "\n") {
			if line = strings.TrimSpace(line); len(line) >= 16 {
				hide(line) // a PEM key may be logged without its line breaks
			}
		}
	}
	mask := strings.NewReplacer(pairs...)
	payload := func(v any) any {
		raw, err := json.Marshal(v)
		if v == nil || err != nil {
			return v
		}
		return json.RawMessage(mask.Replace(string(raw)))
	}
	call.Endpoint, call.Error = mask.Replace(call.Endpoint), mask.Replace(call.Error)
	call.Request, call.Response = payload(call.Request), payload(call.Response)
	m.IntegrationLogger.Log(ctx, call)
}
