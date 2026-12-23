package composition

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

func TestUninstalledGatewayOnlyFinishesStartedPayments(t *testing.T) {
	ctx := context.Background()
	installed, readErr := true, error(nil)
	gw := installedGateway{
		PaymentGateway: &mocks.MockPaymentGateway{
			GetPaymentMethodsFn: func(context.Context, int64) ([]plugin.PaymentMethod, error) {
				return []plugin.PaymentMethod{{Code: "QRIS"}}, nil
			},
			CreateTransactionFn: func(context.Context, plugin.CreateTxRequest) (*plugin.CreateTxResult, error) {
				return &plugin.CreateTxResult{Reference: "R1"}, nil
			},
			CheckTransactionFn: func(context.Context, plugin.TxRef) (*plugin.TxStatus, error) {
				return &plugin.TxStatus{StatusCode: plugin.TxStatusSuccess}, nil
			},
		},
		installed: func(context.Context) (bool, error) { return installed, readErr },
	}
	methods, err := gw.GetPaymentMethods(ctx, 1)
	require.NoError(t, err)
	assert.Len(t, methods, 1)
	_, err = gw.CreateTransaction(ctx, plugin.CreateTxRequest{})
	require.NoError(t, err)

	installed = false
	methods, err = gw.GetPaymentMethods(ctx, 1)
	require.NoError(t, err)
	assert.Empty(t, methods)
	_, err = gw.CreateTransaction(ctx, plugin.CreateTxRequest{})
	assert.Equal(t, apperr.CodeConflict, apperr.From(err).Code)
	st, err := gw.CheckTransaction(ctx, plugin.TxRef{})
	require.NoError(t, err)
	assert.Equal(t, plugin.TxStatusSuccess, st.StatusCode)

	readErr = errors.New("db down")
	_, err = gw.GetPaymentMethods(ctx, 1)
	require.Error(t, err)
	_, err = gw.CreateTransaction(ctx, plugin.CreateTxRequest{})
	require.Error(t, err)
}

func TestSecretMask(t *testing.T) {
	const pem = "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0B\nAQEFAASCBKcwggSjAgEAAoIB\n-----END PRIVATE KEY-----\n"
	values, readErr := plugin.Values{"code": "MERCHANT-1", "key": `s3cr"t/<key>`, "pem": pem, "empty": ""}, error(nil)
	rec := &mocks.MockIntegrationLogger{}
	log := secretMask{rec, []plugin.Field{
		{Key: "code"}, {Key: "key", Secret: true}, {Key: "pem", Secret: true}, {Key: "empty", Secret: true},
	}, func(context.Context) (plugin.Values, error) { return values, readErr }}

	log.Log(context.Background(), plugin.IntegrationCall{
		Provider: "acme", StatusCode: 200, Endpoint: `/pay?k=s3cr%22t%2F%3Ckey%3E`, Error: `bad key s3cr"t/<key>`,
		Request: map[string]any{
			"merchant": "MERCHANT-1", "private_key": pem, "nested": []any{map[string]string{"x": `s3cr"t/<key>`}},
			"flat": "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIB",
		},
		Response: json.RawMessage(`{"echo":"s3cr\"t/<key>","ok":true}`),
	})
	require.Len(t, rec.Calls, 1)
	raw, err := json.Marshal(rec.Calls[0])
	require.NoError(t, err)
	for _, secret := range []string{"s3cr", "MIIEvQ", "AQEFAAS"} {
		assert.NotContains(t, string(raw), secret)
	}
	assert.Contains(t, string(raw), "MERCHANT-1", "a field that is not secret stays readable")
	assert.Contains(t, string(raw), `"ok":true`)

	readErr = errors.New("db down")
	log.Log(context.Background(), plugin.IntegrationCall{Provider: "acme", Endpoint: pem, Request: pem, Response: pem, Error: pem})
	raw, _ = json.Marshal(rec.Calls[1])
	assert.NotContains(t, string(raw), "MIIEvQ", "nothing is logged that could not be masked")
	assert.Contains(t, string(raw), "acme")

	readErr = nil
	unmarshalable := func() {}
	log.Log(context.Background(), plugin.IntegrationCall{Request: unmarshalable})
	assert.NotNil(t, rec.Calls[2].Request, "the logger marks what it cannot encode")
	assert.Nil(t, rec.Calls[2].Response)
}
