// Package winpay is the WinPay payment gateway (SNAP API): QRIS and virtual
// accounts. API reference: https://docs.winpay.id/category/snap-api
package winpay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

const (
	id   = "winpay"
	qris = "QRIS"

	pathCreateVA   = "/v1.0/transfer-va/create-va"
	pathVAStatus   = "/v1.0/transfer-va/status"
	pathCreateQRIS = "/v1.0/qr/qr-mpm-generate"
	pathQRISStatus = "/v1.0/qr/qr-mpm-query"

	maxResponseBytes = 1 << 20
)

// wib is the timezone WinPay expects in every timestamp.
var wib = time.FixedZone("WIB", 7*60*60)

// channels are the methods this plugin can create. WinPay has no API that lists
// what a merchant may use, so the admin ticks the activated ones.
var channels = []plugin.Option{
	{Value: qris, Label: "QRIS"},
	{Value: "BCA", Label: "BCA Virtual Account"},
	{Value: "BRI", Label: "BRI Virtual Account"},
	{Value: "BNI", Label: "BNI Virtual Account"},
	{Value: "MANDIRI", Label: "Mandiri Virtual Account"},
	{Value: "MANDIRIPC", Label: "Mandiri Payment Code"},
	{Value: "BSI", Label: "BSI Virtual Account"},
	{Value: "PERMATA", Label: "Permata Virtual Account"},
	{Value: "CIMB", Label: "CIMB Niaga Virtual Account"},
	{Value: "DANAMON", Label: "Danamon Virtual Account"},
	{Value: "MUAMALAT", Label: "Muamalat Virtual Account"},
	{Value: "SINARMAS", Label: "Sinarmas Virtual Account"},
	{Value: "MAYBANK", Label: "Maybank Virtual Account"},
	{Value: "BNC", Label: "Bank Neo Commerce Virtual Account"},
	{Value: "BTN", Label: "BTN Virtual Account"},
	{Value: "BJB", Label: "BJB Virtual Account"},
	{Value: "JATIM", Label: "Bank Jatim Virtual Account"},
}

// Plugin describes the WinPay gateway to the core.
func Plugin() plugin.GatewayPlugin {
	return plugin.GatewayPlugin{
		ID:   id,
		Name: "WinPay",
		About: plugin.About{
			Description: "QRIS and virtual accounts through the WinPay SNAP API.",
			Author:      "WHCMS", URL: "https://docs.winpay.id",
		},
		Fields: []plugin.Field{
			{Key: "partner_id", Label: "Partner ID", Required: true, Env: "WINPAY_PARTNER_ID", Help: "The client key you got from WinPay."},
			{Key: "mode", Label: "Mode", Required: true, Default: "sandbox", Env: "WINPAY_ENV", Options: []plugin.Option{
				{Value: "sandbox", Label: "Sandbox"}, {Value: "production", Label: "Production"},
			}},
			{Key: "private_key", Label: "Your private key", Required: true, Secret: true, Multiline: true, Env: "WINPAY_PRIVATE_KEY",
				Help: "The RSA private key that belongs to the public key you gave to WinPay. Stored encrypted."},
			{Key: "public_key", Label: "WinPay public key", Required: true, Multiline: true, Env: "WINPAY_PUBLIC_KEY",
				Help: "WinPay signs its payment notifications with this key. It is different for sandbox and production."},
			{Key: "channels", Label: "Payment channels", Required: true, Multiple: true, Options: channels, Env: "WINPAY_CHANNELS",
				Help: "Tick only the channels WinPay activated for your account."},
			{Key: "base_url", Label: "Base URL", Env: "WINPAY_BASE_URL",
				Help: "Only for a custom endpoint, such as the local mock server. Leave blank to use the URL of the selected mode."},
		},
		New: func(h plugin.Host) plugin.PaymentGateway {
			return &gateway{host: h, http: &http.Client{Timeout: 30 * time.Second}}
		},
	}
}

type gateway struct {
	host plugin.Host
	http *http.Client
}

var _ plugin.PaymentGateway = (*gateway)(nil)

func (g *gateway) config(ctx context.Context) (plugin.Values, error) {
	v, err := g.host.Config(ctx)
	if err != nil {
		return nil, apperr.Internal(fmt.Errorf("winpay: read settings: %w", err))
	}
	return v, nil
}

// GetPaymentMethods lists the channels the admin ticked.
func (g *gateway) GetPaymentMethods(ctx context.Context, _ int64) ([]plugin.PaymentMethod, error) {
	v, err := g.config(ctx)
	if err != nil || v["partner_id"] == "" || v["private_key"] == "" {
		return nil, err
	}
	enabled := strings.Split(v["channels"], ",")
	var out []plugin.PaymentMethod
	for _, c := range channels {
		if slices.Contains(enabled, c.Value) {
			out = append(out, plugin.PaymentMethod{Code: c.Value, Name: c.Label})
		}
	}
	return out, nil
}

type money struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

func rupiah(n int64) money { return money{Value: strconv.FormatInt(n, 10) + ".00", Currency: "IDR"} }

func (m money) int64() (int64, error) {
	whole, _, _ := strings.Cut(m.Value, ".")
	n, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, apperr.External(id, fmt.Errorf("invalid amount %q", m.Value))
	}
	return n, nil
}

type extra struct {
	ContractID string `json:"contractId,omitempty"`
	TrxID      string `json:"trxId,omitempty"`
	Channel    string `json:"channel,omitempty"`
}

// CreateTransaction opens a one-time virtual account or a dynamic QRIS.
func (g *gateway) CreateTransaction(ctx context.Context, req plugin.CreateTxRequest) (*plugin.CreateTxResult, error) {
	if !slices.ContainsFunc(channels, func(o plugin.Option) bool { return o.Value == req.Method }) {
		return nil, apperr.Validation("unknown WinPay channel: " + req.Method)
	}
	expires := g.host.Clock.Now().Add(time.Duration(req.ExpiryMinutes) * time.Minute).In(wib).Format(time.RFC3339)

	if req.Method == qris {
		var out struct {
			QRContent      string `json:"qrContent"`
			QRURL          string `json:"qrUrl"`
			AdditionalInfo extra  `json:"additionalInfo"`
		}
		err := g.call(ctx, pathCreateQRIS, "2004700", map[string]any{
			"partnerReferenceNo": req.MerchantOrderID,
			"amount":             rupiah(req.Amount),
			"validityPeriod":     expires,
			"additionalInfo":     map[string]any{"isStatic": false},
		}, &out)
		if err != nil {
			return nil, err
		}
		return &plugin.CreateTxResult{
			Reference: out.AdditionalInfo.ContractID, Amount: req.Amount,
			QRString: out.QRContent, QRImageURL: out.QRURL,
		}, nil
	}

	var out struct {
		Data struct {
			VANumber       string `json:"virtualAccountNo"`
			TotalAmount    money  `json:"totalAmount"`
			AdditionalInfo extra  `json:"additionalInfo"`
		} `json:"virtualAccountData"`
	}
	err := g.call(ctx, pathCreateVA, "2002700", map[string]any{
		"virtualAccountName":    accountName(req.CustomerName),
		"trxId":                 req.MerchantOrderID,
		"totalAmount":           rupiah(req.Amount),
		"virtualAccountTrxType": "c",
		"expiredDate":           expires,
		"additionalInfo":        extra{Channel: req.Method},
	}, &out)
	if err != nil {
		return nil, err
	}
	amount, err := out.Data.TotalAmount.int64()
	if err != nil {
		return nil, err
	}
	return &plugin.CreateTxResult{
		Reference: out.Data.AdditionalInfo.ContractID, Amount: amount, VANumber: out.Data.VANumber,
	}, nil
}

var notInAccountName = regexp.MustCompile(`[^A-Za-z0-9_\- ]+`)

// accountName fits a name into the 5 to 24 plain characters WinPay accepts.
func accountName(name string) string {
	name = strings.TrimSpace(notInAccountName.ReplaceAllString(name, ""))
	if len(name) < 5 {
		name = strings.TrimSpace("Client " + name)
	}
	return strings.TrimSpace(name[:min(len(name), 24)])
}

// CheckTransaction asks WinPay for the status of a virtual account or QRIS.
func (g *gateway) CheckTransaction(ctx context.Context, tx plugin.TxRef) (*plugin.TxStatus, error) {
	if tx.Method == qris {
		var out struct {
			Status      string `json:"latestTransactionStatus"`
			Description string `json:"transactionStatusDesc"`
			Amount      money  `json:"amount"`
		}
		err := g.call(ctx, pathQRISStatus, "2005100", map[string]any{
			"originalPartnerReferenceNo": tx.MerchantOrderID,
			"serviceCode":                "47",
			"additionalInfo":             extra{ContractID: tx.Created.Reference},
		}, &out)
		if err != nil {
			return nil, err
		}
		switch out.Status {
		case "00":
			// feeAmount is what WinPay keeps from the merchant, not a fee the
			// client paid on top, so it is not reported as Fee.
			return paid(tx, out.Amount, out.Description)
		case "01", "02", "03", "07": // 07 "Not Found": nobody has paid this QRIS yet
			return &plugin.TxStatus{StatusCode: plugin.TxStatusPending, StatusMessage: out.Description}, nil
		case "04", "05", "06":
			return &plugin.TxStatus{StatusCode: plugin.TxStatusCancelled, StatusMessage: out.Description}, nil
		}
		return nil, apperr.External(id, fmt.Errorf("QRIS %s has status %q", tx.MerchantOrderID, out.Status))
	}

	var out struct {
		Data struct {
			Flag        string `json:"paymentFlagStatus"`
			TotalAmount money  `json:"totalAmount"`
		} `json:"virtualAccountData"`
	}
	err := g.call(ctx, pathVAStatus, "2002600", map[string]any{
		"virtualAccountNo": tx.Created.VANumber,
		"additionalInfo":   extra{ContractID: tx.Created.Reference, TrxID: tx.MerchantOrderID, Channel: tx.Method},
	}, &out)
	if err != nil {
		return nil, err
	}
	switch out.Data.Flag {
	case "00":
		return paid(tx, out.Data.TotalAmount, "paid")
	case "01":
		return &plugin.TxStatus{StatusCode: plugin.TxStatusPending, StatusMessage: "unpaid"}, nil
	case "02":
		// More than one payment reached a one-time account. The invoice is paid
		// either way; the message tells the admin to look at the rest.
		return paid(tx, out.Data.TotalAmount, "paid more than once, check the WinPay dashboard")
	}
	return nil, apperr.External(id, fmt.Errorf("virtual account of %s has status %q", tx.MerchantOrderID, out.Data.Flag))
}

func paid(tx plugin.TxRef, m money, message string) (*plugin.TxStatus, error) {
	amount, err := m.int64()
	if err != nil {
		return nil, err
	}
	return &plugin.TxStatus{
		Reference: tx.Created.Reference, Amount: amount, StatusCode: plugin.TxStatusSuccess, StatusMessage: message,
	}, nil
}

// ParseWebhook handles the VA and QRIS payment notifications. WinPay appends
// /v1.0/transfer-va/payment or /v1.0/qr/qr-mpm-notify to the registered URL.
func (g *gateway) ParseWebhook(ctx context.Context, r *http.Request) (*plugin.WebhookEvent, error) {
	v, err := g.config(ctx)
	if err != nil {
		return nil, err
	}
	key, err := publicKey(v["public_key"])
	if err != nil {
		return nil, fmt.Errorf("%w: WinPay public key: %w", plugin.ErrBadSignature, err)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	// WinPay signs the public path, whose start a proxy may have changed.
	callback, err := url.Parse(g.host.CallbackURL)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	_, appended, _ := strings.Cut(r.URL.Path, "/webhooks/"+id)
	if !verify(key, http.MethodPost, callback.Path+appended, body, r.Header.Get("X-Timestamp"), r.Header.Get("X-Signature")) {
		return nil, plugin.ErrBadSignature
	}

	var in struct {
		TrxID          string `json:"trxId"`
		PartnerRefNo   string `json:"originalPartnerReferenceNo"`
		AdditionalInfo extra  `json:"additionalInfo"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, apperr.Validation("invalid WinPay notification")
	}
	if in.PartnerRefNo != "" {
		return &plugin.WebhookEvent{
			MerchantOrderID: in.PartnerRefNo, Method: qris, Data: json.RawMessage(body),
			Reply: map[string]string{"responseCode": "2005200", "responseMessage": "success"},
		}, nil
	}
	return &plugin.WebhookEvent{
		MerchantOrderID: in.TrxID, Method: in.AdditionalInfo.Channel, Data: json.RawMessage(body),
		Reply: map[string]string{"responseCode": "2002500", "responseMessage": "Successful"},
	}, nil
}

func baseURL(v plugin.Values) string {
	if v["base_url"] != "" {
		return strings.TrimRight(v["base_url"], "/")
	}
	if v["mode"] == "production" {
		return "https://snap.winpay.id"
	}
	return "https://sandbox-snap.winpay.id"
}

// call sends one signed request and decodes the answer into out. Any response
// code other than want is an error.
func (g *gateway) call(ctx context.Context, path, want string, payload map[string]any, out any) error {
	v, err := g.config(ctx)
	if err != nil {
		return err
	}
	if v["partner_id"] == "" || v["private_key"] == "" {
		return apperr.Conflict("WinPay is not configured")
	}
	key, err := privateKey(v["private_key"])
	if err != nil {
		return apperr.Internal(fmt.Errorf("winpay private key: %w", err))
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return apperr.Internal(err)
	}
	timestamp := g.host.Clock.Now().In(wib).Format(time.RFC3339)
	signature, err := sign(key, http.MethodPost, path, body, timestamp)
	if err != nil {
		return apperr.Internal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL(v)+path, bytes.NewReader(body))
	if err != nil {
		return apperr.Internal(err)
	}
	for name, value := range map[string]string{
		"Content-Type":  "application/json",
		"X-TIMESTAMP":   timestamp,
		"X-SIGNATURE":   signature,
		"X-PARTNER-ID":  v["partner_id"],
		"X-EXTERNAL-ID": uuid.NewString(),
		"CHANNEL-ID":    "WEB",
	} {
		req.Header.Set(name, value)
	}

	log := plugin.IntegrationCall{Provider: id, Endpoint: path, Method: http.MethodPost, Request: payload}
	defer func() { g.host.Log.Log(ctx, log) }()
	fail := func(err error) error {
		log.Error = err.Error()
		return apperr.External(id, err)
	}

	start := g.host.Clock.Now()
	resp, err := g.http.Do(req)
	log.LatencyMS = g.host.Clock.Now().Sub(start).Milliseconds()
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	log.StatusCode = resp.StatusCode
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fail(err)
	}
	var result struct {
		Code    string `json:"responseCode"`
		Message string `json:"responseMessage"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return fail(fmt.Errorf("HTTP %d: answer is not JSON", resp.StatusCode))
	}
	log.Response = json.RawMessage(data)
	if resp.StatusCode != http.StatusOK || result.Code != want {
		log.Error = result.Code + " " + result.Message
		return apperr.Newf(apperr.CodeExternal, "winpay error: %s", result.Message).WithCause(errors.New(log.Error))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fail(err)
	}
	log.Success = true
	return nil
}
