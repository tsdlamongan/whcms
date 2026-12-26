package plugin

import (
	"context"
	"errors"
	"net/http"
)

// PaymentMethod is one gateway payment channel.
type PaymentMethod struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Image string `json:"image"`
	Fee   int64  `json:"fee"`
	// Gateway is the ID of the plugin offering this method. The core fills it in.
	Gateway string `json:"gateway"`
}

// CreateTxRequest asks the gateway to open a payment.
type CreateTxRequest struct {
	MerchantOrderID string
	Amount          int64
	Method          string
	ProductDetails  string
	Email           string
	Phone           string
	CustomerName    string
	ReturnURL       string
	CallbackURL     string
	ExpiryMinutes   int
}

// BankAccount is one manual-transfer destination account (non-secret -
// account numbers here are display instructions, not credentials).
type BankAccount struct {
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
}

// CreateTxResult is the gateway response to CreateTransaction. Set a VANumber, a
// QR code or BankAccounts to show the payment on the invoice page; with only a
// PaymentURL the client is redirected there.
type CreateTxResult struct {
	Reference    string
	PaymentURL   string
	VANumber     string
	QRString     string // QRIS text; the page draws the code
	QRImageURL   string // for a gateway that only has a picture of the code
	Amount       int64
	BankAccounts []BankAccount
	Note         string
}

// TxStatus is the gateway's view of a transaction.
type TxStatus struct {
	Reference string
	// Amount is the gross amount the gateway settled - for a channel whose
	// fee is passed on to the customer, this already includes Fee.
	Amount        int64
	Fee           int64
	StatusCode    string // "00" success, "01" pending, "02" cancelled/failed
	StatusMessage string
}

// Status codes for TxStatus.StatusCode.
const (
	TxStatusSuccess   = "00"
	TxStatusPending   = "01"
	TxStatusCancelled = "02"
)

// TxRef identifies an earlier transaction for CheckTransaction.
type TxRef struct {
	MerchantOrderID string
	Method          string
	Created         CreateTxResult // what CreateTransaction returned for it
}

// ErrBadSignature is returned by ParseWebhook for a request the gateway did not
// sign; the sender gets HTTP 400.
var ErrBadSignature = errors.New("invalid webhook signature")

// WebhookEvent says which order a gateway webhook is about. It carries no paid
// or failed flag on purpose: the core always asks CheckTransaction.
type WebhookEvent struct {
	MerchantOrderID string
	Method          string // channel really used, when the payer could change it
	Data            any    // logged and stored with the payment; leave out secrets
	Reply           any    // JSON body of the 200 answer; nil answers plain "OK"
}

// PaymentGateway is what a payment gateway plugin implements.
type PaymentGateway interface {
	// GetPaymentMethods lists the channels that accept amount (whole rupiah), the
	// most used first: the invoice page shows five and folds the rest.
	// Return none, without an error, while the plugin is not configured.
	GetPaymentMethods(ctx context.Context, amount int64) ([]PaymentMethod, error)
	CreateTransaction(ctx context.Context, req CreateTxRequest) (*CreateTxResult, error)
	// CheckTransaction asks the gateway for the current status. It is the only
	// thing that can mark an invoice paid, so it must never echo webhook data.
	CheckTransaction(ctx context.Context, tx TxRef) (*TxStatus, error)
	// ParseWebhook verifies the signature of a POST to Host.CallbackURL.
	ParseWebhook(ctx context.Context, r *http.Request) (*WebhookEvent, error)
}

// GatewayPlugin describes a payment gateway. List it in backend/plugins/plugins.go.
type GatewayPlugin struct {
	ID     string // lowercase; stored on transactions, so never change it
	Name   string // shown to admins
	About  About
	Fields []Field
	New    func(Host) PaymentGateway
}
