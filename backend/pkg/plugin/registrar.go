package plugin

import (
	"context"
	"time"
)

// DomainAvailability is one result of a bulk availability check.
type DomainAvailability struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Premium   bool   `json:"premium"`
	Price     int64  `json:"price"` // register price for a 1-year term
	// Sellable: the extension has an ACTIVE row in Domain Pricing, i.e. the
	// shop actually sells it. An extension that is not on sale is shown as
	// such (no price, no add-to-cart) and checkout refuses it; Price is only
	// meaningful when Sellable.
	Sellable bool `json:"sellable"`
	// DocumentRequired: the extension needs identity/legal documents after
	// registration (.co.id, .or.id, .ac.id, .sch.id, .ponpes.id) - shown at
	// checkout so the client is not surprised by the upload step.
	DocumentRequired bool `json:"document_required"`
	// RegisterPrices is the full year-1..10 register price matrix, set only
	// when Price was sourced from an active TLDPricing row (the one pricing
	// source that isn't a flat annual rate - see domains.overlayPricing).
	// Premium-domain/length-tier overrides and the live-registrar-quote
	// fallback ARE flat annual rates, so callers can safely assume
	// Price * years for those and only need this map otherwise - nil when
	// unavailable.
	RegisterPrices map[string]int64 `json:"register_prices,omitempty"`
	// Promos are the running promotions by number of years. RegisterPrices and
	// Price already hold the promotional prices.
	Promos map[string]DomainPromo `json:"promos,omitempty"`
}

// DomainPromo is a promotion on a registration price.
type DomainPromo struct {
	RegularPrice int64     `json:"regular_price"`
	EndsAt       time.Time `json:"ends_at"`
}

// RegistrantContact is a domain registrant/admin contact.
type RegistrantContact struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Company   string `json:"company"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Address1  string `json:"address1"`
	City      string `json:"city"`
	State     string `json:"state"`
	Postcode  string `json:"postcode"`
	Country   string `json:"country"`
}

// RegisterDomainRequest asks the registrar to register a domain.
type RegisterDomainRequest struct {
	Name    string
	Years   int
	NS      []string
	Contact RegistrantContact
}

// TransferDomainRequest asks the registrar to transfer a domain in.
type TransferDomainRequest struct {
	Name    string
	Years   int
	NS      []string
	Contact RegistrantContact
	EPPCode string
}

// DomainVerificationInfo is the registrar's document/verification and refund
// view of a domain (RDash `is_required_document`, `verification_status`,
// `status_reason`, `is_refundable`). It rides along on every register,
// transfer and sync result.
type DomainVerificationInfo struct {
	DocumentRequired bool
	Verification     DomainVerification // "" when the registrar did not report one
	StatusReason     string
	Refundable       bool
}

// DomainResult is returned by register/transfer/renew calls.
type DomainResult struct {
	Name       string
	Status     string
	ExpiryDate time.Time
	OrderID    string // registrar-side order/reference id
	DomainVerificationInfo
}

// DNSRecord is one DNS record at the registrar.
type DNSRecord struct {
	Type  string `json:"type"`
	Host  string `json:"host"`
	Value string `json:"value"`
	TTL   int    `json:"ttl"`
	Prio  int    `json:"prio"`
}

// DomainSyncInfo is the registrar's current view of a domain.
type DomainSyncInfo struct {
	Status     string
	ExpiryDate time.Time
	NS         []string
	DomainVerificationInfo
}

// RegistrarAccountInfo is the reseller account profile/balance used for a
// registrar connectivity/health check (admin registrar "Test" action).
type RegistrarAccountInfo struct {
	AccountID string
	Name      string
	Currency  string
	Balance   int64 // whole IDR
}

// RegistrarCatalogPrice is one TLD's full registrar-side cost pricing, as
// returned by ListCatalogPrices - the registrar's source-of-truth pricelist
// used to seed/import TLDPricing rows instead of hand-typing every TLD.
type RegistrarCatalogPrice struct {
	Extension      string // e.g. ".co.id" (leading dot, lowercase)
	Currency       string
	RegisterPrices map[string]int64 // year "1".."10" -> registrar cost
	RenewPrices    map[string]int64 // year "1".."10" -> registrar cost
	TransferPrice  int64
	RestorePrice   int64
}

// RegistrarModule is implemented by the rdash adapter.
type RegistrarModule interface {
	CheckAvailability(ctx context.Context, names []string) ([]DomainAvailability, error)
	Register(ctx context.Context, req RegisterDomainRequest) (*DomainResult, error)
	Transfer(ctx context.Context, req TransferDomainRequest) (*DomainResult, error)
	Renew(ctx context.Context, name string, years int) (*DomainResult, error)
	GetNameservers(ctx context.Context, name string) ([]string, error)
	UpdateNameservers(ctx context.Context, name string, ns []string) error
	GetContact(ctx context.Context, name string) (*RegistrantContact, error)
	UpdateContact(ctx context.Context, name string, c RegistrantContact) error
	GetEPPCode(ctx context.Context, name string) (string, error)
	GetDNSRecords(ctx context.Context, name string) ([]DNSRecord, error)
	UpdateDNSRecords(ctx context.Context, name string, recs []DNSRecord) error
	SyncDomain(ctx context.Context, name string) (*DomainSyncInfo, error)
	AccountInfo(ctx context.Context) (*RegistrarAccountInfo, error)
	// ListCatalogPrices returns the registrar's full TLD pricelist
	// (paginating through every page). Read-only, no side effects - feeds
	// the admin TLD Pricing "Import from Registrar" flow.
	ListCatalogPrices(ctx context.Context) ([]RegistrarCatalogPrice, error)
	// DocumentUploadLink returns the registrar-hosted page where the
	// registrant uploads the documents a domain requires. The registrar has no
	// upload API - the link is the only way in, and it is a bearer secret:
	// fetch it on demand, never persist or log it.
	DocumentUploadLink(ctx context.Context, name string) (string, error)
	// ResendVerification re-sends the registrant's domain verification email.
	ResendVerification(ctx context.Context, name string) error
}
