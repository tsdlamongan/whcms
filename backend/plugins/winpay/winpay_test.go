package winpay

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin/plugintest"
)

// The sample callback, key and signature published on
// https://docs.winpay.id/payments/snap-api/signature-callback-validation
const (
	docsPath      = "/sandbox_prod/url_listener.php/v1.0/transfer-va/payment"
	docsTimestamp = "2024-01-11T08:57:55+07:00"
	docsPublicKey = "MIGeMA0GCSqGSIb3DQEBAQUAA4GMADCBiAKBgHGK10J1oBbCD75Wy8P5rL8zzCz9lpHZ7OIHVaO4vlX0tjpKD887ldaTLl4Vdhc6I88OHscV/ijQ7OQ07IpWLAoSm7VKpuiUDt9xUx9dCHAIrH6DDNOI95z2b6jxwh81ZTC+LCDsEb5b797dmxa7Kv8kABjoNt8JR33E9p3d7uzrAgMBAAE="
	docsSignature = "Zng8tJgtK2lPd8CP89KyO1OGEKXn1tFfXevTGIn5IhHYDpobp7+4uvuczP5HwldghO5mzkh03v6wnggoZev8M2RyKegbrRaIr66KbAgr6sfKfH9MfkXFcEKpF/am8QMr4oExKPdYTdGEr6pq6m1CzUjFQsyu9z6JuMGrjXrxFXU="
	docsBody      = `{
        "partnerServiceId" : "    9042",
        "customerNo" : "00000009",
        "virtualAccountNo" : "    904200000009",
        "virtualAccountName" : "WINPAY - fiandi",
        "trxId" : "INV-000000023220",
        "paymentRequestId" : "45539",
        "paidAmount" : {
          "value" : "10000.00",
          "currency" : "IDR"
        },
        "trxDateTime" : "2024-01-11T08:57:55+07:00",
        "additionalInfo" : {
          "contractId" : "si1cd5671d-2ffe-4cca-aff0-b8ee9bc1c041",
          "channel" : "BSI"
        }
    }`
)

func docsWebhook(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/anything", strings.NewReader(body))
	r.Header.Set("X-Timestamp", docsTimestamp)
	r.Header.Set("X-Signature", docsSignature)
	return r
}

func newGateway(v plugin.Values, callbackURL string) (plugin.PaymentGateway, *mocks.MockIntegrationLogger) {
	log := &mocks.MockIntegrationLogger{}
	return Plugin().New(plugin.Host{
		Config:      func(context.Context) (plugin.Values, error) { return v, nil },
		CallbackURL: callbackURL,
		Log:         log,
		Clock:       &mocks.MockClock{FixedTime: time.Date(2026, 7, 3, 3, 0, 0, 0, time.UTC)},
	}), log
}

func TestParseWebhookAcceptsWinPaysOwnSample(t *testing.T) {
	gw, _ := newGateway(plugin.Values{"public_key": docsPublicKey}, "https://billing.example"+docsPath)

	ev, err := gw.ParseWebhook(context.Background(), docsWebhook(docsBody))
	require.NoError(t, err)
	assert.Equal(t, "INV-000000023220", ev.MerchantOrderID)
	assert.Equal(t, "BSI", ev.Method)
	assert.Equal(t, map[string]string{"responseCode": "2002500", "responseMessage": "Successful"}, ev.Reply)

	_, err = gw.ParseWebhook(context.Background(), docsWebhook(strings.Replace(docsBody, "10000.00", "90000.00", 1)))
	require.ErrorIs(t, err, plugin.ErrBadSignature, "changed after signing")
	short := docsWebhook(docsBody)
	short.Header.Set("X-Signature", "AAAA")
	_, err = gw.ParseWebhook(context.Background(), short)
	require.ErrorIs(t, err, plugin.ErrBadSignature)
}

func TestParseWebhookQRISAndRejections(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	gw, _ := newGateway(plugin.Values{"public_key": base64.StdEncoding.EncodeToString(pub)}, "https://billing.example/api/v1/webhooks/winpay")
	received := "/api/v1/webhooks/winpay"
	send := func(path, body string) (*plugin.WebhookEvent, error) {
		sig, err := sign(key, http.MethodPost, path, []byte(body), docsTimestamp)
		require.NoError(t, err)
		r := docsWebhook(body)
		r.URL.Path = received
		r.Header.Set("X-Signature", sig)
		return gw.ParseWebhook(context.Background(), r)
	}

	ev, err := send("/api/v1/webhooks/winpay", `{"originalPartnerReferenceNo":"INV-1-01","latestTransactionStatus":"00","additionalInfo":{"channel":"QRIS"}}`)
	require.NoError(t, err)
	assert.Equal(t, "INV-1-01", ev.MerchantOrderID)
	assert.Equal(t, qris, ev.Method)
	assert.Equal(t, map[string]string{"responseCode": "2005200", "responseMessage": "success"}, ev.Reply)

	received = "/behind-a-proxy/webhooks/winpay/v1.0/transfer-va/payment"
	ev, err = send("/api/v1/webhooks/winpay/v1.0/transfer-va/payment", `{"trxId":"INV-2-01","additionalInfo":{"channel":"BNI"}}`)
	require.NoError(t, err, "WinPay signs the path it appended")
	assert.Equal(t, "INV-2-01", ev.MerchantOrderID)
	_, err = send("/api/v1/webhooks/winpay", `{"trxId":"INV-2-01"}`)
	require.ErrorIs(t, err, plugin.ErrBadSignature, "signed without the appended path")
	received = "/api/v1/webhooks/winpay"

	_, err = send("/some/other/path", `{"trxId":"INV-1-01"}`)
	require.ErrorIs(t, err, plugin.ErrBadSignature, "signed for another URL")
	_, err = send("/api/v1/webhooks/winpay", `not json`)
	assert.Equal(t, apperr.CodeValidation, apperr.From(err).Code)
	_, err = gw.ParseWebhook(context.Background(), docsWebhook(docsBody))
	require.ErrorIs(t, err, plugin.ErrBadSignature, "signed with another key")

	unconfigured, _ := newGateway(plugin.Values{}, "https://billing.example/api/v1/webhooks/winpay")
	_, err = unconfigured.ParseWebhook(context.Background(), docsWebhook(docsBody))
	require.ErrorIs(t, err, plugin.ErrBadSignature)
}

// winpayServer answers every call with reply and checks the signed headers.
func winpayServer(t *testing.T, status int, reply string) (plugin.PaymentGateway, *mocks.MockIntegrationLogger, *map[string]any) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	sent := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		assert.Equal(t, "2026-07-03T10:00:00+07:00", r.Header.Get("X-Timestamp"))
		assert.Equal(t, "partner-1", r.Header.Get("X-Partner-Id"))
		assert.NotEmpty(t, r.Header.Get("X-External-Id"))
		assert.NotEmpty(t, r.Header.Get("Channel-Id"))
		assert.True(t, verify(&key.PublicKey, r.Method, r.URL.Path, body, r.Header.Get("X-Timestamp"), r.Header.Get("X-Signature")))
		assert.NoError(t, json.Unmarshal(body, &sent))
		sent["path"] = r.URL.Path
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	gw, log := newGateway(plugin.Values{
		"partner_id": "partner-1", "base_url": srv.URL + "/", "channels": "QRIS,BCA",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
	}, "https://billing.example/api/v1/webhooks/winpay")
	return gw, log, &sent
}

func TestGetPaymentMethods(t *testing.T) {
	gw, _, _ := winpayServer(t, http.StatusOK, `{}`)
	methods, err := gw.GetPaymentMethods(context.Background(), 50000)
	require.NoError(t, err)
	assert.Equal(t, []plugin.PaymentMethod{{Code: "QRIS", Name: "QRIS"}, {Code: "BCA", Name: "BCA Virtual Account"}}, methods)

	unconfigured, _ := newGateway(plugin.Values{"channels": "QRIS"}, "")
	methods, err = unconfigured.GetPaymentMethods(context.Background(), 50000)
	require.NoError(t, err)
	assert.Empty(t, methods)
	_, err = unconfigured.CreateTransaction(context.Background(), plugin.CreateTxRequest{Method: qris})
	assert.Equal(t, apperr.CodeConflict, apperr.From(err).Code)
}

func TestCreateVirtualAccount(t *testing.T) {
	gw, log, sent := winpayServer(t, http.StatusOK, `{"responseCode":"2002700","responseMessage":"Success","virtualAccountData":{
		"virtualAccountNo":"   22691000003212","totalAmount":{"value":"25000.00","currency":"IDR"},"additionalInfo":{"channel":"BCA","contractId":"ci-1"}}}`)

	res, err := gw.CreateTransaction(context.Background(), plugin.CreateTxRequest{
		MerchantOrderID: "INV-1-01", Amount: 25000, Method: "BCA", CustomerName: "Budi (Santoso)", ExpiryMinutes: 60,
	})
	require.NoError(t, err)
	assert.Equal(t, &plugin.CreateTxResult{Reference: "ci-1", Amount: 25000, VANumber: "   22691000003212"}, res)
	assert.Equal(t, map[string]any{
		"path": pathCreateVA, "virtualAccountName": "Budi Santoso", "trxId": "INV-1-01", "virtualAccountTrxType": "c",
		"totalAmount": map[string]any{"value": "25000.00", "currency": "IDR"},
		"expiredDate": "2026-07-03T11:00:00+07:00", "additionalInfo": map[string]any{"channel": "BCA"},
	}, *sent)
	require.Len(t, log.Calls, 1)
	assert.True(t, log.Calls[0].Success)

	_, err = gw.CreateTransaction(context.Background(), plugin.CreateTxRequest{Method: "NOPE"})
	assert.Equal(t, apperr.CodeValidation, apperr.From(err).Code)
}

func TestCreateQRIS(t *testing.T) {
	gw, _, sent := winpayServer(t, http.StatusOK, `{"responseCode":"2004700","responseMessage":"Success","qrContent":null,
		"qrUrl":"https://winpay.example/qr.png","additionalInfo":{"contractId":"qr-1","isStatic":false}}`)

	res, err := gw.CreateTransaction(context.Background(), plugin.CreateTxRequest{MerchantOrderID: "INV-1-01", Amount: 50000, Method: qris, ExpiryMinutes: 60})
	require.NoError(t, err)
	assert.Equal(t, &plugin.CreateTxResult{Reference: "qr-1", Amount: 50000, QRImageURL: "https://winpay.example/qr.png"}, res)
	assert.Equal(t, map[string]any{
		"path": pathCreateQRIS, "partnerReferenceNo": "INV-1-01", "amount": map[string]any{"value": "50000.00", "currency": "IDR"},
		"validityPeriod": "2026-07-03T11:00:00+07:00", "additionalInfo": map[string]any{"isStatic": false},
	}, *sent)
}

func TestCheckTransaction(t *testing.T) {
	va := func(flag string) string {
		return `{"responseCode":"2002600","virtualAccountData":{"paymentFlagStatus":"` + flag + `","totalAmount":{"value":"25000.00","currency":"IDR"}}}`
	}
	qr := func(status string) string {
		return `{"responseCode":"2005100","latestTransactionStatus":"` + status + `","amount":{"value":"25000.00","currency":"IDR"},"feeAmount":{"value":"14.00","currency":"IDR"}}`
	}
	for _, tt := range []struct {
		name, method, reply, want string
	}{
		{"va paid", "BCA", va("00"), plugin.TxStatusSuccess},
		{"va paid more than once", "BCA", va("02"), plugin.TxStatusSuccess},
		{"va unpaid", "BCA", va("01"), plugin.TxStatusPending},
		{"va unknown", "BCA", va("09"), ""},
		{"qris paid", qris, qr("00"), plugin.TxStatusSuccess},
		{"qris pending", qris, qr("03"), plugin.TxStatusPending},
		{"qris cancelled", qris, qr("05"), plugin.TxStatusCancelled},
		{"qris not paid yet", qris, qr("07"), plugin.TxStatusPending},
		{"qris unknown", qris, qr("09"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gw, _, sent := winpayServer(t, http.StatusOK, tt.reply)
			st, err := gw.CheckTransaction(context.Background(), plugin.TxRef{
				MerchantOrderID: "INV-1-01", Method: tt.method,
				Created: plugin.CreateTxResult{Reference: "ci-1", VANumber: "   22691000003212"},
			})
			if tt.want == "" {
				require.Error(t, err, "an unclear status must not close the transaction")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, st.StatusCode)
			assert.Zero(t, st.Fee)
			if tt.want == plugin.TxStatusSuccess {
				assert.Equal(t, int64(25000), st.Amount)
				assert.Equal(t, "ci-1", st.Reference)
			}
			delete(*sent, "path")
			if tt.method == qris {
				assert.Equal(t, map[string]any{"originalPartnerReferenceNo": "INV-1-01", "serviceCode": "47", "additionalInfo": map[string]any{"contractId": "ci-1"}}, *sent)
			} else {
				assert.Equal(t, map[string]any{"virtualAccountNo": "   22691000003212", "additionalInfo": map[string]any{"contractId": "ci-1", "trxId": "INV-1-01", "channel": "BCA"}}, *sent)
			}
		})
	}
}

func TestErrorsAreReportedAndLogged(t *testing.T) {
	for _, tt := range []struct {
		name, reply, want string
		status            int
	}{
		{"refused by WinPay", `{"responseCode":"4092701","responseMessage":"Duplicate trxId"}`, "Duplicate trxId", http.StatusConflict},
		{"wrong code with HTTP 200", `{"responseCode":"5002700","responseMessage":"General Error"}`, "General Error", http.StatusOK},
		{"not JSON", `<html>`, "winpay error", http.StatusBadGateway},
		{"no amount", `{"responseCode":"2002700","virtualAccountData":{}}`, "winpay error", http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gw, log, _ := winpayServer(t, tt.status, tt.reply)
			_, err := gw.CreateTransaction(context.Background(), plugin.CreateTxRequest{MerchantOrderID: "INV-1-01", Amount: 25000, Method: "BCA", ExpiryMinutes: 60})
			require.Error(t, err)
			assert.Equal(t, apperr.CodeExternal, apperr.From(err).Code)
			assert.Contains(t, err.Error(), tt.want)
			assert.Len(t, log.Calls, 1)
		})
	}

	gw, log := newGateway(plugin.Values{"partner_id": "p", "private_key": docsPublicKey}, "")
	_, err := gw.CreateTransaction(context.Background(), plugin.CreateTxRequest{Method: qris})
	assert.Equal(t, apperr.CodeInternal, apperr.From(err).Code, "a key that is not a private key")
	assert.Empty(t, log.Calls)
}

func TestKeyFormats(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	bare := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))
	pkcs8PEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))
	for name, in := range map[string]string{
		"pkcs1 base64 with line breaks": bare[:64] + "\r\n" + bare[64:] + "\n",
		"pkcs8 pem":                     pkcs8PEM,
		"pem with spaces for newlines":  strings.ReplaceAll(pkcs8PEM, "\n", " "),
		"pem with escaped newlines":     strings.ReplaceAll(pkcs8PEM, "\n", `\n`),
	} {
		got, err := privateKey(in)
		require.NoError(t, err, name)
		assert.True(t, key.Equal(got), name)
	}
	_, err = publicKey(bare)
	require.Error(t, err)
}

func TestAccountName(t *testing.T) {
	for in, want := range map[string]string{
		"Budi Santoso":                       "Budi Santoso",
		"Al":                                 "Client Al",
		"":                                   "Client",
		"José ☕":                             "Client Jos",
		"PT Maju Mundur Sejahtera Abadi Tbk": "PT Maju Mundur Sejahtera",
	} {
		assert.Equal(t, want, accountName(in))
	}
}

func TestBaseURL(t *testing.T) {
	assert.Equal(t, "https://sandbox-snap.winpay.id", baseURL(plugin.Values{"mode": "sandbox"}))
	assert.Equal(t, "https://snap.winpay.id", baseURL(plugin.Values{"mode": "production"}))
	assert.Equal(t, "http://localhost:9090", baseURL(plugin.Values{"mode": "production", "base_url": "http://localhost:9090/"}))
}

func TestContract(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	plugintest.Gateway(t, Plugin(), "BCA", func(apiURL string) plugin.Values {
		return plugin.Values{
			"partner_id": "partner-1", "mode": "sandbox", "base_url": apiURL, "channels": "QRIS,BCA", "public_key": docsPublicKey,
			"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		}
	})
}
