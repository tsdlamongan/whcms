// Package rdash implements ports.RegistrarModule against the real Dewabiz
// "RDash" domain reseller API (default base https://api.dewabiz.co.id/v1,
// OpenAPI: https://api.dewabiz.co.id/swagger/v1).
//
// Protocol:
//   - HTTP Basic auth `reseller_id:api_key`.
//   - Requests are application/x-www-form-urlencoded (form fields), except
//     GETs which pass query parameters.
//   - Every response uses the JSON envelope {success, data, message}; 422
//     validation failures additionally carry {errors: {field: [messages]}}.
//     Dates are YYYY-MM-DD.
//   - 404 -> unknown domain, 409 -> taken/duplicate, 400/422 -> invalid input.
//
// The provider's domain model is a resource graph (reseller -> customer ->
// contact -> domain) keyed by a numeric domain_id, not the domain name, for
// every per-domain mutation. This adapter hides that entirely behind the
// name-keyed ports.RegistrarModule surface:
//
//	GET  /domains/availability             CheckAvailability (one name/call - no bulk endpoint)
//	POST /domains                          Register (creates a registrar customer+contact first)
//	POST /domains/transfer                 Transfer (creates a registrar customer+contact first)
//	POST /domains/{id}/renew               Renew (id + current expiry resolved via /domains/details)
//	GET  /domains/details?domain_name=     GetNameservers / SyncDomain (nameservers embedded in the detail payload)
//	PUT  /domains/{id}/ns                  UpdateNameservers
//	GET  /domains/details?domain_name=     GetContact (registrant_contact embedded in the detail payload)
//	PUT  /domains/{id}/contacts            UpdateContact (creates a fresh contact, applied to all 4 roles)
//	GET  /domains/{id}/auth_code           GetEPPCode
//	POST /domains/{id}/documents/link      DocumentUploadLink (registrar-hosted upload page; no upload API exists)
//	POST /domains/{id}/verification/resend ResendVerification (registrant email verification)
//	GET  /domains/{id}/dns                 GetDNSRecords
//	POST /domains/{id}/dns                 UpdateDNSRecords (replaces the full record set)
//	GET  /account/profile, /account/balance AccountInfo (registrar test-connection)
//	GET  /account/prices                   ListCatalogPrices (paginated, no domainExtension filter - full pricelist)
//
// Behavior: 30s per-request timeout, GETs retried twice on 5xx/network
// errors (POST/PUT never auto-retried), circuit-breaker-lite (consecutive
// transport failures open the breaker for a cooldown window during which
// calls fail fast with an EXTERNAL apperr), every HTTP call logged through
// ports.IntegrationLogger with sensitive keys redacted.
package rdash

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"golang.org/x/sync/singleflight"
)

// Provider is the integration-log provider name.
const Provider = "rdash"

const (
	defaultBaseURL          = "https://api.dewabiz.co.id/v1"
	defaultTimeout          = 30 * time.Second
	defaultRetryDelay       = 250 * time.Millisecond
	defaultBreakerThreshold = 5
	defaultBreakerCooldown  = 60 * time.Second

	dateFormat     = "2006-01-02"
	maxGetRetries  = 2
	maxBodyBytes   = 1 << 20 // 1 MiB response cap
	maxNameservers = 5
)

// Config holds the RDash connection settings. Zero fields fall back to the
// documented defaults in New. ResellerID/APIKey are the static fallback used
// when resolve (see New) is nil, errors, or is bypassed - e.g. the env vars.
type Config struct {
	BaseURL          string        // default https://api.dewabiz.co.id/v1 (RDASH_BASE_URL)
	ResellerID       string        // Basic auth user (RDASH_RESELLER_ID)
	APIKey           string        // Basic auth password (RDASH_API_KEY)
	Timeout          time.Duration // per-request timeout, default 30s
	RetryDelay       time.Duration // delay between GET retries, default 250ms
	BreakerThreshold int           // consecutive transport failures that open the breaker, default 5
	BreakerCooldown  time.Duration // fast-fail window once open, default 60s
}

// Credentials are the live base URL ("custom endpoint")/reseller_id/api_key
// resolved fresh per call - see New's resolve parameter.
type Credentials struct {
	BaseURL    string
	ResellerID string
	APIKey     string
}

// Client is the RDash adapter. It is safe for concurrent use.
type Client struct {
	cfg     Config
	resolve func(ctx context.Context) (Credentials, error)
	hc      *http.Client
	log     ports.IntegrationLogger
	clock   ports.Clock

	mu        sync.Mutex
	fails     int       // consecutive transport failures
	openUntil time.Time // breaker fast-fail deadline (zero = closed)

	// customers merges concurrent ensureCustomer calls for one email: an order
	// with several domains runs its register jobs side by side.
	customers singleflight.Group
}

// Compile-time interface assertions.
var (
	_ ports.RegistrarModule = (*Client)(nil)
	_ ports.DomainSniper    = (*Client)(nil)
)

// New builds a Client. hc, log and clock may be nil (a default 30s-timeout
// http.Client, a no-op logger and the system clock are used respectively).
//
// resolve, when non-nil, is consulted at the start of every HTTP round-trip
// to get the *effective* base URL ("custom endpoint")/reseller_id/api_key
// for that call - this is what lets an admin-configured value (encrypted at
// rest for the API key, e.g. via the domains module's registrar-update
// endpoint) take effect without restarting the process: no caching, just a
// fresh read each call, the same "cheap DB read in front of a much slower
// external call" tradeoff already accepted elsewhere in this codebase (e.g.
// settings reads). If resolve is nil or returns an error, Config's static
// BaseURL/ResellerID/APIKey (the env-var values) are used instead - a
// resolver error never fails the operation outright, it just falls back and
// logs a warning.
func New(cfg Config, resolve func(ctx context.Context) (Credentials, error), hc *http.Client, log ports.IntegrationLogger, clock ports.Clock) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = defaultRetryDelay
	}
	if cfg.BreakerThreshold <= 0 {
		cfg.BreakerThreshold = defaultBreakerThreshold
	}
	if cfg.BreakerCooldown <= 0 {
		cfg.BreakerCooldown = defaultBreakerCooldown
	}
	if hc == nil {
		hc = &http.Client{Timeout: cfg.Timeout}
	}
	if log == nil {
		log = nopLogger{}
	}
	if clock == nil {
		clock = sysClock{}
	}
	return &Client{cfg: cfg, resolve: resolve, hc: hc, log: log, clock: clock}
}

// Wire shapes

// envelope is the Dewabiz response wrapper. Single-resource/action endpoints
// use {success, data, message[, errors]}; paginated list endpoints (GET
// /customers, /domains, /account/prices, /account/transactions, contact
// lists) instead return a bare {data, links, meta} with no success/message
// field at all. Success is a pointer so "absent" (list endpoints - trust the
// HTTP status) can be told apart from "explicitly false" (action endpoints
// disagreeing with a 2xx status).
type envelope struct {
	Success *bool               `json:"success"`
	Message string              `json:"message"`
	Data    json.RawMessage     `json:"data"`
	Errors  map[string][]string `json:"errors"`
	Meta    *listMeta           `json:"meta"`
}

// listMeta is the pagination block a bare-list envelope (GET /account/prices
// and friends) carries alongside `data`.
type listMeta struct {
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
}

// contactItem is a Dewabiz contact resource, embedded in domain details or
// returned by /customers/{id}/contacts.
type contactItem struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Organization string `json:"organization"`
	Street1      string `json:"street_1"`
	City         string `json:"city"`
	State        string `json:"state"`
	CountryCode  string `json:"country_code"`
	PostalCode   string `json:"postal_code"`
	Voice        string `json:"voice"`
}

// toRegistrantContact maps a Dewabiz contact onto ports.RegistrantContact.
// Name is split on the first space (Dewabiz has no first/last split); any
// remainder (street_2, fax) has no home in the port's flat contact shape and
// is dropped.
func (c contactItem) toRegistrantContact() ports.RegistrantContact {
	first, last := c.Name, ""
	if i := strings.IndexByte(c.Name, ' '); i >= 0 {
		first, last = c.Name[:i], strings.TrimSpace(c.Name[i+1:])
	}
	return ports.RegistrantContact{
		FirstName: first,
		LastName:  last,
		Company:   c.Organization,
		Email:     c.Email,
		Phone:     c.Voice,
		Address1:  c.Street1,
		City:      c.City,
		State:     c.State,
		Postcode:  c.PostalCode,
		Country:   strings.ToUpper(c.CountryCode),
	}
}

// domainPayload is the register/transfer/renew/details/show response body -
// every one of those endpoints returns the same domain object shape.
type domainPayload struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Nameserver1 string `json:"nameserver_1"`
	Nameserver2 string `json:"nameserver_2"`
	Nameserver3 string `json:"nameserver_3"`
	Nameserver4 string `json:"nameserver_4"`
	Nameserver5 string `json:"nameserver_5"`
	Customer    *struct {
		ID int64 `json:"id"`
	} `json:"customer"`
	RegistrantContact *contactItem `json:"registrant_contact"`
	Status            *int         `json:"status"`
	StatusLabel       string       `json:"status_label"`
	ExpiredAt         string       `json:"expired_at"`

	// Document / verification lifecycle (docs.dewabiz.co.id "Auto
	// Activation"). Absent on endpoints that return a trimmed domain object;
	// the register example carries a null numeric verification_status with a
	// populated label, hence the label fallback.
	IsRequiredDocument      *flexBool `json:"is_required_document"`
	VerificationStatus      *int      `json:"verification_status"`
	VerificationStatusLabel string    `json:"verification_status_label"`
	StatusReason            *string   `json:"status_reason"`
	IsRefundable            *flexBool `json:"is_refundable"`
}

// flexBool decodes a JSON boolean the API sometimes sends as 0/1 or "0"/"1"
// (is_required_document: 0, is_premium: false in the same payload).
type flexBool bool

// UnmarshalJSON accepts true/false, numbers and numeric/boolean strings.
func (b *flexBool) UnmarshalJSON(raw []byte) error {
	v := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	switch strings.ToLower(v) {
	case "true", "1":
		*b = true
	case "false", "0", "", "null":
		*b = false
	default:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("rdash: not a boolean: %s", raw)
		}
		*b = n != 0
	}
	return nil
}

// verification maps the wire verification fields onto the port: 0 Waiting,
// 1 Verifying, 2 Document Validating, 3 Active; the numeric code wins, the
// label is the fallback. is_required_document falls back to the documented
// TLD list only when the registrar did not report it at all.
func (d domainPayload) verification() ports.DomainVerificationInfo {
	info := ports.DomainVerificationInfo{
		DocumentRequired: domain.NameRequiresDocuments(d.Name),
		Verification:     verificationFromLabel(d.VerificationStatusLabel),
	}
	if d.IsRequiredDocument != nil {
		info.DocumentRequired = bool(*d.IsRequiredDocument)
	}
	if d.VerificationStatus != nil {
		switch *d.VerificationStatus {
		case 0:
			info.Verification = domain.VerificationWaiting
		case 1:
			info.Verification = domain.VerificationVerifying
		case 2:
			info.Verification = domain.VerificationDocumentValidating
		case 3:
			info.Verification = domain.VerificationActive
		}
	}
	if d.StatusReason != nil {
		info.StatusReason = strings.TrimSpace(*d.StatusReason)
	}
	if d.IsRefundable != nil {
		info.Refundable = bool(*d.IsRefundable)
	}
	return info
}

// verificationFromLabel maps a verification_status_label ("Document
// Validating") to the enum; unknown labels are "not reported".
func verificationFromLabel(label string) domain.DomainVerification {
	switch strings.ToLower(strings.Join(strings.Fields(label), "_")) {
	case "waiting":
		return domain.VerificationWaiting
	case "verifying":
		return domain.VerificationVerifying
	case "document_validating":
		return domain.VerificationDocumentValidating
	case "active":
		return domain.VerificationActive
	}
	return domain.VerificationNone
}

// nameservers collects the non-empty nameserver_1..5 fields.
func (d domainPayload) nameservers() []string {
	out := make([]string, 0, maxNameservers)
	for _, ns := range []string{d.Nameserver1, d.Nameserver2, d.Nameserver3, d.Nameserver4, d.Nameserver5} {
		if ns != "" {
			out = append(out, ns)
		}
	}
	return out
}

// statusString prefers the human status_label (register/transfer responses
// have been observed with a null numeric `status` but a populated label);
// falls back to the numeric registry status code.
func (d domainPayload) statusString() string {
	if d.StatusLabel != "" {
		return strings.ToLower(d.StatusLabel)
	}
	if d.Status == nil {
		return ""
	}
	switch *d.Status {
	case 0:
		return "pending"
	case 1:
		return "active"
	case 2:
		return "expired"
	case 3:
		return "pending delete"
	case 4:
		return "deleted"
	case 5:
		return "pending transfer"
	case 6:
		return "transferred away"
	case 7:
		return "suspended"
	case 8:
		return "rejected"
	default:
		return ""
	}
}

func (d domainPayload) toResult() (*ports.DomainResult, error) {
	exp, err := parseDate(d.ExpiredAt)
	if err != nil {
		return nil, err
	}
	return &ports.DomainResult{
		Name:                   d.Name,
		Status:                 d.statusString(),
		ExpiryDate:             exp,
		OrderID:                strconv.FormatInt(d.ID, 10),
		DomainVerificationInfo: d.verification(),
	}, nil
}

// dnsRecordItem is one GET/POST /domains/{id}/dns record.
type dnsRecordItem struct {
	Prefix  string `json:"prefix"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
}

// hasPriority reports whether the registrar puts the priority in front of the
// content for this record type.
func hasPriority(recType string) bool {
	return strings.EqualFold(recType, "MX") || strings.EqualFold(recType, "SRV")
}

// toPort maps a wire DNS record onto ports.DNSRecord, splitting the
// "priority value" MX/SRV content back into Prio/Value.
func (it dnsRecordItem) toPort() ports.DNSRecord {
	rec := ports.DNSRecord{Type: strings.ToUpper(it.Type), Host: it.Prefix, Value: it.Content, TTL: it.TTL}
	if hasPriority(it.Type) {
		if prio, val, ok := splitPriority(it.Content); ok {
			rec.Prio, rec.Value = prio, val
		}
	}
	return rec
}

// splitPriority parses a "<priority> <value>" MX/SRV content string.
func splitPriority(content string) (int, string, bool) {
	parts := strings.SplitN(strings.TrimSpace(content), " ", 2)
	if len(parts) != 2 {
		return 0, content, false
	}
	p, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, content, false
	}
	return p, parts[1], true
}

// ports.RegistrarModule

// CheckAvailability checks each name individually (the real API has no bulk
// endpoint), concurrently - at up to 10 names per call (dto.go), this keeps
// wall-clock latency close to one round trip instead of stacking them up.
// Price is enriched from GET /account/prices (one lookup per distinct
// extension among names, cached for the call) since the availability
// endpoint itself carries no pricing.
func (c *Client) CheckAvailability(ctx context.Context, names []string) ([]ports.DomainAvailability, error) {
	clean := make([]string, 0, len(names))
	for _, n := range names {
		if n = normalizeName(n); n != "" {
			clean = append(clean, n)
		}
	}
	if len(clean) == 0 {
		return nil, apperr.Validation("at least one domain name is required")
	}

	var (
		mu        sync.Mutex
		priceMemo = map[string]*priceResult{}
		wg        sync.WaitGroup
	)
	out := make([]ports.DomainAvailability, len(clean))
	errs := make([]error, len(clean))

	for i, name := range clean {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()

			// This is a single-resource endpoint (one domain per call), so the
			// real API returns `data` as a single object, not an array -
			// unlike list endpoints such as GET /domains.
			var data struct {
				Name      string `json:"name"`
				Available int    `json:"available"`
			}
			q := url.Values{"domain": {name}}
			if err := c.do(ctx, http.MethodGet, "/domains/availability", q, nil, &data); err != nil {
				errs[i] = err
				return
			}
			avail := ports.DomainAvailability{Name: name}
			avail.Available = data.Available != 0
			if data.Name != "" {
				avail.Name = data.Name
			}

			ext := extensionOf(name)
			price, err := c.priceForExtensionMemoized(ctx, ext, &mu, priceMemo)
			if err != nil {
				errs[i] = err
				return
			}
			avail.Price = price
			out[i] = avail
		}(i, name)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// priceResult memoizes one extension's 1-year price lookup (or its error)
// across concurrent CheckAvailability goroutines.
type priceResult struct {
	once  sync.Once
	price int64
	err   error
}

// priceForExtensionMemoized runs priceForYear1 at most once per extension per
// CheckAvailability call, even when looked up from multiple goroutines
// concurrently.
func (c *Client) priceForExtensionMemoized(ctx context.Context, ext string, mu *sync.Mutex, memo map[string]*priceResult) (int64, error) {
	mu.Lock()
	r, ok := memo[ext]
	if !ok {
		r = &priceResult{}
		memo[ext] = r
	}
	mu.Unlock()

	r.once.Do(func() {
		r.price, r.err = c.priceForYear1(ctx, ext)
	})
	return r.price, r.err
}

// priceForYear1 fetches the 1-year registration price for a domain extension
// (e.g. ".my.id") via GET /account/prices. Returns 0 (no error) when the
// registrar has no price on file for it - the caller falls back to catalog
// pricing in that case.
func (c *Client) priceForYear1(ctx context.Context, ext string) (int64, error) {
	if ext == "" {
		return 0, nil
	}
	var items []struct {
		DomainExtension struct {
			Extension string `json:"extension"`
		} `json:"domain_extension"`
		Registration map[string]any `json:"registration"`
	}
	q := url.Values{"domainExtension[extension]": {ext}, "limit": {"1"}}
	if err := c.do(ctx, http.MethodGet, "/account/prices", q, nil, &items); err != nil {
		return 0, err
	}
	for _, it := range items {
		if !strings.EqualFold(it.DomainExtension.Extension, ext) {
			continue
		}
		if v, ok := it.Registration["1"]; ok {
			if n, ok := toInt64Lenient(v); ok {
				return n, nil
			}
		}
	}
	return 0, nil
}

// extensionOf returns the registry extension of a registrable domain name -
// everything after the first label (e.g. "example.co.id" -> ".co.id").
func extensionOf(name string) string {
	i := strings.IndexByte(name, '.')
	if i < 0 {
		return ""
	}
	return name[i:]
}

// toInt64Lenient parses a JSON number that Dewabiz sometimes encodes as a
// string within the same map (observed: registration["1"] as a quoted
// string while other years are plain numbers).
func toInt64Lenient(v any) (int64, bool) {
	switch t := v.(type) {
	case float64:
		return int64(t), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

// Register registers a new domain: creates a registrar customer+contact from
// the given registrant contact, then registers the domain under it.
func (c *Client) Register(ctx context.Context, req ports.RegisterDomainRequest) (*ports.DomainResult, error) {
	name := normalizeName(req.Name)
	if name == "" {
		return nil, apperr.Validation("domain name is required")
	}
	customerID, err := c.ensureCustomer(ctx, req.Contact)
	if err != nil {
		return nil, err
	}
	return c.RegisterForCustomer(ctx, name, req.Years, customerID, req.NS)
}

// RegisterForCustomer registers a domain under an already-resolved registrar
// customer (POST /domains only - Register's per-call customer lookup is what a
// hot retry loop must not pay for). A 2xx whose result cannot be read is
// reported as an ambiguous registrar error (the order may well be placed).
func (c *Client) RegisterForCustomer(ctx context.Context, name string, years int, customerID int64, ns []string) (*ports.DomainResult, error) {
	name = normalizeName(name)
	if name == "" {
		return nil, apperr.Validation("domain name is required")
	}
	if customerID <= 0 {
		return nil, apperr.Validation("registrar customer id is required")
	}
	form := url.Values{
		"name":        {name},
		"period":      {strconv.Itoa(atLeastOne(years))},
		"customer_id": {strconv.FormatInt(customerID, 10)},
	}
	addNameservers(form, ns)

	var data domainPayload
	if err := c.do(ctx, http.MethodPost, "/domains", nil, form, &data); err != nil {
		return nil, err
	}
	res, err := data.toResult()
	if err != nil {
		return nil, apperr.External(Provider, &ports.RegistrarCallError{
			HTTPStatus: http.StatusOK, Ambiguous: true, Message: "unreadable registration result", Err: err,
		})
	}
	return res, nil
}

// EnsureCustomer finds or creates the registrar customer for contact and
// returns its id (the same lookup Register runs on every call).
func (c *Client) EnsureCustomer(ctx context.Context, contact ports.RegistrantContact) (int64, error) {
	return c.ensureCustomer(ctx, contact)
}

// IsAvailable is one availability probe: GET /domains/availability and
// nothing else (CheckAvailability also looks up the TLD price per name).
func (c *Client) IsAvailable(ctx context.Context, name string) (bool, error) {
	name = normalizeName(name)
	if name == "" {
		return false, apperr.Validation("domain name is required")
	}
	var data struct {
		Available int `json:"available"`
	}
	if err := c.do(ctx, http.MethodGet, "/domains/availability", url.Values{"domain": {name}}, nil, &data); err != nil {
		return false, err
	}
	return data.Available != 0, nil
}

// Transfer transfers a domain in using its EPP/auth code: creates a
// registrar customer+contact from the given registrant contact, then starts
// the transfer under it.
func (c *Client) Transfer(ctx context.Context, req ports.TransferDomainRequest) (*ports.DomainResult, error) {
	name := normalizeName(req.Name)
	if name == "" {
		return nil, apperr.Validation("domain name is required")
	}
	if strings.TrimSpace(req.EPPCode) == "" {
		return nil, apperr.Validation("EPP/auth code is required")
	}
	customerID, err := c.ensureCustomer(ctx, req.Contact)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"name":        {name},
		"auth_code":   {req.EPPCode},
		"period":      {strconv.Itoa(atLeastOne(req.Years))},
		"customer_id": {strconv.FormatInt(customerID, 10)},
	}
	addNameservers(form, req.NS)

	var data domainPayload
	if err := c.do(ctx, http.MethodPost, "/domains/transfer", nil, form, &data); err != nil {
		return nil, err
	}
	return data.toResult()
}

// Renew extends a domain registration by years (minimum 1). The registrar
// requires the domain's current expiry date, so this first resolves the
// domain's id+expiry via /domains/details.
func (c *Client) Renew(ctx context.Context, name string, years int) (*ports.DomainResult, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	currentDate := detail.ExpiredAt
	if currentDate == "" {
		currentDate = c.clock.Now().UTC().Format(dateFormat)
	}
	form := url.Values{
		"period":       {strconv.Itoa(atLeastOne(years))},
		"current_date": {currentDate},
	}
	var data domainPayload
	path := fmt.Sprintf("/domains/%d/renew", detail.ID)
	if err := c.do(ctx, http.MethodPost, path, nil, form, &data); err != nil {
		return nil, err
	}
	return data.toResult()
}

// GetNameservers returns the domain's current nameservers (embedded in the
// domain-details payload; there is no dedicated nameservers endpoint).
func (c *Client) GetNameservers(ctx context.Context, name string) ([]string, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	return detail.nameservers(), nil
}

// UpdateNameservers replaces the domain's nameservers (2-4 hostnames).
func (c *Client) UpdateNameservers(ctx context.Context, name string, ns []string) error {
	if len(ns) < 2 {
		return apperr.Validation("at least two nameservers are required")
	}
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return err
	}
	form := url.Values{}
	addNameservers(form, ns)
	path := fmt.Sprintf("/domains/%d/ns", detail.ID)
	return c.do(ctx, http.MethodPut, path, nil, form, nil)
}

// GetContact returns the registrant contact on file (embedded in the
// domain-details payload).
func (c *Client) GetContact(ctx context.Context, name string) (*ports.RegistrantContact, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if detail.RegistrantContact == nil {
		return nil, apperr.NotFound("registrant contact")
	}
	rc := detail.RegistrantContact.toRegistrantContact()
	return &rc, nil
}

// UpdateContact replaces the registrant contact: creates a fresh registrar
// contact from c and applies it to all four contact roles (admin, tech,
// billing, registrant) - the registrar has no bare "registrant only" update.
func (c *Client) UpdateContact(ctx context.Context, name string, contact ports.RegistrantContact) error {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return err
	}
	if detail.Customer == nil {
		return apperr.External(Provider, fmt.Errorf("domain %s has no linked registrar customer", name))
	}
	contactID, err := c.createContact(ctx, detail.Customer.ID, contact)
	if err != nil {
		return err
	}
	id := strconv.FormatInt(contactID, 10)
	form := url.Values{
		"admin_contact_id":      {id},
		"tech_contact_id":       {id},
		"billing_contact_id":    {id},
		"registrant_contact_id": {id},
	}
	path := fmt.Sprintf("/domains/%d/contacts", detail.ID)
	return c.do(ctx, http.MethodPut, path, nil, form, nil)
}

// GetEPPCode returns the domain's EPP/auth code.
func (c *Client) GetEPPCode(ctx context.Context, name string) (string, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return "", err
	}
	var code string
	path := fmt.Sprintf("/domains/%d/auth_code", detail.ID)
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &code); err != nil {
		return "", err
	}
	return code, nil
}

// GetDNSRecords returns the DNS records hosted at the registrar.
func (c *Client) GetDNSRecords(ctx context.Context, name string) ([]ports.DNSRecord, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	var items []dnsRecordItem
	path := fmt.Sprintf("/domains/%d/dns", detail.ID)
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &items); err != nil {
		return nil, err
	}
	out := make([]ports.DNSRecord, 0, len(items))
	for _, it := range items {
		out = append(out, it.toPort())
	}
	return out, nil
}

// UpdateDNSRecords replaces the full DNS record set (POST /domains/{id}/dns
// is documented to replace all existing records).
func (c *Client) UpdateDNSRecords(ctx context.Context, name string, recs []ports.DNSRecord) error {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return err
	}
	form := url.Values{}
	for i, rec := range recs {
		content := rec.Value
		if hasPriority(rec.Type) {
			content = fmt.Sprintf("%d %s", rec.Prio, rec.Value)
		}
		ttl := rec.TTL
		if ttl <= 0 {
			ttl = 3600
		}
		prefix := fmt.Sprintf("records[%d]", i)
		form.Set(prefix+"[name]", rec.Host)
		form.Set(prefix+"[type]", strings.ToUpper(rec.Type))
		form.Set(prefix+"[content]", content)
		form.Set(prefix+"[ttl]", strconv.Itoa(ttl))
	}
	path := fmt.Sprintf("/domains/%d/dns", detail.ID)
	return c.do(ctx, http.MethodPost, path, nil, form, nil)
}

// SyncDomain returns the registrar's current view of the domain (status,
// expiry, nameservers) via the same domain-details lookup used elsewhere.
func (c *Client) SyncDomain(ctx context.Context, name string) (*ports.DomainSyncInfo, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	exp, err := parseDate(detail.ExpiredAt)
	if err != nil {
		return nil, err
	}
	return &ports.DomainSyncInfo{
		Status: detail.statusString(), ExpiryDate: exp, NS: detail.nameservers(),
		DomainVerificationInfo: detail.verification(),
	}, nil
}

// DocumentUploadLink asks the registrar for the hosted page where the
// registrant uploads the documents the domain requires (POST
// /domains/{id}/documents/link). The registrar has no upload API: this link
// is the whole mechanism, and it is a bearer secret - it is neither stored
// nor logged (the integration log redacts this endpoint's response). The
// link is checked to be an absolute http(s) URL before it is handed on, so a
// malformed or hostile value can never reach a client's browser.
func (c *Client) DocumentUploadLink(ctx context.Context, name string) (string, error) {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return "", err
	}
	var link string
	path := fmt.Sprintf("/domains/%d/documents/link", detail.ID)
	if err := c.do(ctx, http.MethodPost, path, nil, nil, &link); err != nil {
		return "", err
	}
	link = strings.TrimSpace(link)
	u, perr := url.Parse(link)
	if link == "" || perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", apperr.Conflict("the registrar returned no document upload link for this domain")
	}
	return link, nil
}

// ResendVerification re-sends the registrant's domain verification email
// (POST /domains/{id}/verification/resend).
func (c *Client) ResendVerification(ctx context.Context, name string) error {
	detail, err := c.detailsByName(ctx, name)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/domains/%d/verification/resend", detail.ID), nil, nil, nil)
}

// AccountInfo fetches the reseller account profile and balance
// (GET /account/profile, GET /account/balance) for the registrar
// test-connection endpoint.
func (c *Client) AccountInfo(ctx context.Context) (*ports.RegistrarAccountInfo, error) {
	var profile struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(ctx, http.MethodGet, "/account/profile", nil, nil, &profile); err != nil {
		return nil, err
	}
	var bal struct {
		Currency string `json:"currency"`
		Balance  string `json:"balance"`
	}
	if err := c.do(ctx, http.MethodGet, "/account/balance", nil, nil, &bal); err != nil {
		return nil, err
	}
	amount, err := parseRupiah(bal.Balance)
	if err != nil {
		return nil, err
	}
	return &ports.RegistrarAccountInfo{
		AccountID: strconv.FormatInt(profile.ID, 10),
		Name:      profile.Name,
		Currency:  bal.Currency,
		Balance:   amount,
	}, nil
}

const (
	catalogPageSize = 100 // items requested per page
	catalogMaxPages = 50  // defensive backstop only - a real catalog is a few hundred TLDs at most
)

// catalogPriceItem is one entry of GET /account/prices's data array when
// called without a domainExtension filter (confirmed optional-and-means-all
// against the live API spec - omitting it returns every extension the
// reseller account can sell, not an error).
type catalogPriceItem struct {
	DomainExtension struct {
		Extension string `json:"extension"`
	} `json:"domain_extension"`
	Currency     string         `json:"currency"`
	Registration map[string]any `json:"registration"`
	Renewal      map[string]any `json:"renewal"`
	Transfer     string         `json:"transfer"`
	Redemption   string         `json:"redemption"` // restore/redemption price
}

// toCatalogPrice converts one wire item into ports.RegistrarCatalogPrice.
func (it catalogPriceItem) toCatalogPrice() (ports.RegistrarCatalogPrice, error) {
	transfer, err := parseRupiah(it.Transfer)
	if err != nil {
		return ports.RegistrarCatalogPrice{}, err
	}
	restore, err := parseRupiah(it.Redemption)
	if err != nil {
		return ports.RegistrarCatalogPrice{}, err
	}
	return ports.RegistrarCatalogPrice{
		Extension:      strings.ToLower(it.DomainExtension.Extension),
		Currency:       it.Currency,
		RegisterPrices: yearPrices(it.Registration),
		RenewPrices:    yearPrices(it.Renewal),
		TransferPrice:  transfer,
		RestorePrice:   restore,
	}, nil
}

// yearPrices converts a Dewabiz year->price map (values sometimes numbers,
// sometimes quoted strings - same inconsistency toInt64Lenient already
// handles for the single-extension lookup) into map["1".."10"]int64,
// dropping any entry that doesn't parse as a number.
func yearPrices(m map[string]any) map[string]int64 {
	out := make(map[string]int64, len(m))
	for k, v := range m {
		if n, ok := toInt64Lenient(v); ok {
			out[k] = n
		}
	}
	return out
}

// ListCatalogPrices fetches the registrar's full TLD pricelist (GET
// /account/prices with no domainExtension filter, paginating through every
// page) - feeds the admin TLD Pricing "Import from Registrar" flow.
func (c *Client) ListCatalogPrices(ctx context.Context) ([]ports.RegistrarCatalogPrice, error) {
	var out []ports.RegistrarCatalogPrice
	for page := 1; page <= catalogMaxPages; page++ {
		var items []catalogPriceItem
		q := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(catalogPageSize)}}
		meta, err := c.doPaged(ctx, http.MethodGet, "/account/prices", q, nil, &items)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			cp, err := it.toCatalogPrice()
			if err != nil {
				return nil, err
			}
			out = append(out, cp)
		}
		if len(items) == 0 || meta == nil || page >= meta.LastPage {
			break
		}
	}
	return out, nil
}

// Customer/contact provisioning (Dewabiz requires a registrar-side
// customer+contact graph behind every domain; ports.RegistrantContact is
// flat, so the adapter creates these transparently).

// detailsByName resolves the full domain detail - including the numeric
// domain_id and linked customer_id every per-domain endpoint needs - from a
// domain name via GET /domains/details.
func (c *Client) detailsByName(ctx context.Context, name string) (*domainPayload, error) {
	name = normalizeName(name)
	if name == "" {
		return nil, apperr.Validation("domain name is required")
	}
	var data domainPayload
	q := url.Values{"domain_name": {name}}
	if err := c.do(ctx, http.MethodGet, "/domains/details", q, nil, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// rdashMinNameLen is the minimum length Dewabiz's validator accepts for a
// customer/contact "name" or "organization" field (its rejection reads
// "The organization must be at least 3 characters."). Neither field is
// optional in WHCMS's own client profile, so a real Company/name value can
// legitimately be shorter than this - resolve both with an escalating
// fallback (full name -> email) that is always long enough, rather than
// making Company a required, real-company-name field for every individual
// client.
const rdashMinNameLen = 3

// contactNameAndOrg resolves the "name" and "organization" registrar fields
// from a registrant contact, guaranteeing both meet rdashMinNameLen: name
// falls back full-name -> email, and organization falls back
// company -> (already-resolved) name - which is itself guaranteed long
// enough because a validated email address is always well over 3 characters.
func contactNameAndOrg(contact ports.RegistrantContact) (name, org string) {
	name = strings.TrimSpace(contact.FirstName + " " + contact.LastName)
	if len(name) < rdashMinNameLen {
		name = contact.Email
	}
	org = contact.Company
	if len(org) < rdashMinNameLen {
		org = name
	}
	return name, org
}

// voice formats a phone number for the registrar, which refuses separators:
// "+62 812-3456-7890" becomes "+6281234567890".
func voice(phone string) string {
	return strings.Map(func(r rune) rune {
		if r == '+' || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, phone)
}

// ensureCustomer returns the registrar customer id for contact's email,
// reusing an existing one when the reseller already has a customer under
// that email (Dewabiz rejects POST /customers outright for a duplicate email
// - "Email has already on this reseller" - so a client's second, third, ...
// domain must reuse their first-registration customer rather than trying to
// create a duplicate) and otherwise creating a fresh one. The registrar
// customer login (password) is internal reseller-panel bookkeeping never
// surfaced to WHCMS end users, so a random one is generated per call.
func (c *Client) ensureCustomer(ctx context.Context, contact ports.RegistrantContact) (int64, error) {
	id, err, _ := c.customers.Do(strings.ToLower(contact.Email), func() (any, error) {
		return c.findOrCreateCustomer(ctx, contact)
	})
	if err != nil {
		return 0, err
	}
	return id.(int64), nil
}

func (c *Client) findOrCreateCustomer(ctx context.Context, contact ports.RegistrantContact) (int64, error) {
	if id, err := c.findCustomerByEmail(ctx, contact.Email); err != nil {
		return 0, err
	} else if id != 0 {
		return id, nil
	}

	pw, err := domain.GeneratePassword(24)
	if err != nil {
		return 0, apperr.Internal(fmt.Errorf("rdash: generate customer credential: %w", err))
	}
	name, org := contactNameAndOrg(contact)
	form := url.Values{
		"name":                  {name},
		"email":                 {contact.Email},
		"password":              {pw},
		"password_confirmation": {pw},
		"organization":          {org},
		"street_1":              {contact.Address1},
		"city":                  {contact.City},
		"state":                 {contact.State},
		"country_code":          {strings.ToUpper(contact.Country)},
		"postal_code":           {contact.Postcode},
		"voice":                 {voice(contact.Phone)},
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/customers", nil, form, &created); err != nil {
		// Another process may have created the customer since the lookup.
		emailRefused := slices.ContainsFunc(apperr.From(err).Details, func(d apperr.FieldError) bool { return d.Field == "email" })
		if emailRefused {
			if id, findErr := c.findCustomerByEmail(ctx, contact.Email); findErr == nil && id != 0 {
				return id, nil
			}
		}
		return 0, err
	}
	return created.ID, nil
}

// findCustomerByEmail looks up an existing Dewabiz customer by email via GET
// /customers?email= (a paginated list endpoint - see envelope's doc comment).
// Returns 0 (no error) when no customer has that email yet.
func (c *Client) findCustomerByEmail(ctx context.Context, email string) (int64, error) {
	if email == "" {
		return 0, nil
	}
	var items []contactItem
	q := url.Values{"email": {email}}
	if _, err := c.doPaged(ctx, http.MethodGet, "/customers", q, nil, &items); err != nil {
		return 0, err
	}
	for _, it := range items {
		if strings.EqualFold(it.Email, email) {
			return it.ID, nil
		}
	}
	return 0, nil
}

// createContact creates a registrar contact under customerID from a
// registrant contact (used to apply a fresh contact to all four domain
// contact roles in UpdateContact).
func (c *Client) createContact(ctx context.Context, customerID int64, contact ports.RegistrantContact) (int64, error) {
	name, org := contactNameAndOrg(contact)
	form := url.Values{
		"label":        {"Default"},
		"name":         {name},
		"email":        {contact.Email},
		"organization": {org},
		"street_1":     {contact.Address1},
		"city":         {contact.City},
		"state":        {contact.State},
		"country_code": {strings.ToUpper(contact.Country)},
		"postal_code":  {contact.Postcode},
		"voice":        {voice(contact.Phone)},
	}
	path := fmt.Sprintf("/customers/%d/contacts", customerID)
	var created struct {
		ID int64 `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, path, nil, form, &created); err != nil {
		return 0, err
	}
	return created.ID, nil
}

// addNameservers sets nameserver[0..n-1] form fields, capped at 5 (the
// registrar's maximum).
func addNameservers(form url.Values, ns []string) {
	for i, host := range ns {
		if i >= maxNameservers {
			break
		}
		form.Set(fmt.Sprintf("nameserver[%d]", i), host)
	}
}

// HTTP plumbing

// do runs one logical API call: breaker check, query/form encode, attempt(s)
// with GET retry on transient failures, envelope decode into out.
func (c *Client) do(ctx context.Context, method, path string, query, form url.Values, out any) error {
	_, err := c.doPaged(ctx, method, path, query, form, out)
	return err
}

// doPaged is do, but also returns the envelope's pagination meta (nil when
// the endpoint isn't a paginated list) - used by ListCatalogPrices to walk
// every page of GET /account/prices.
func (c *Client) doPaged(ctx context.Context, method, path string, query, form url.Values, out any) (*listMeta, error) {
	if err := c.checkBreaker(); err != nil {
		return nil, err
	}

	fullPath := path
	if len(query) > 0 {
		fullPath += "?" + query.Encode()
	}

	attempts := 1
	if method == http.MethodGet {
		attempts += maxGetRetries
	}

	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, apperr.External(Provider, ctx.Err())
			case <-time.After(c.cfg.RetryDelay):
			}
		}
		transient, meta, err := c.attempt(ctx, method, fullPath, form, out)
		if err == nil {
			return meta, nil
		}
		lastErr = err
		if !transient {
			return nil, err
		}
	}
	return nil, lastErr
}

// attempt performs a single HTTP round trip. transient reports whether the
// failure is retry-worthy (network error or 5xx).
func (c *Client) attempt(ctx context.Context, method, fullPath string, form url.Values, out any) (transient bool, meta *listMeta, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	creds := c.resolveCredentials(reqCtx)

	var bodyReader io.Reader
	var payload []byte
	if form != nil {
		payload = []byte(form.Encode())
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, creds.BaseURL+fullPath, bodyReader)
	if err != nil {
		return false, nil, apperr.Internal(fmt.Errorf("rdash: build request: %w", err))
	}
	req.SetBasicAuth(creds.ResellerID, creds.APIKey)
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	call := ports.IntegrationCall{Provider: Provider, Endpoint: fullPath, Method: method}
	if form != nil {
		call.Request = redactForm(form)
	}

	start := c.clock.Now()
	resp, err := c.hc.Do(req)
	call.LatencyMS = c.clock.Now().Sub(start).Milliseconds()
	if err != nil {
		c.recordFailure()
		call.Error = err.Error()
		c.logCall(ctx, call)
		return true, nil, apperr.External(Provider, &ports.RegistrarCallError{Message: err.Error(), Ambiguous: true, Err: err})
	}
	defer resp.Body.Close()
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), c.clock.Now())

	call.StatusCode = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		c.recordFailure()
		call.Error = err.Error()
		c.logCall(ctx, call)
		return true, nil, apperr.External(Provider, &ports.RegistrarCallError{
			HTTPStatus: resp.StatusCode, Message: "read response: " + err.Error(), Ambiguous: true, Err: err,
		})
	}
	call.Response = redactResponse(fullPath, raw)

	var env envelope
	parseErr := json.Unmarshal(raw, &env)

	// 5xx: provider fault - counts toward the breaker, retryable for GETs.
	if resp.StatusCode >= 500 {
		c.recordFailure()
		appErr := withWire(mapError(resp.StatusCode, env.Message, env.Errors), resp.StatusCode, retryAfter, env.Message, true)
		call.Error = appErr.Error()
		c.logCall(ctx, call)
		return true, nil, appErr
	}

	if parseErr != nil {
		if resp.StatusCode >= 400 {
			// The server answered with a clear HTTP error but a non-envelope
			// body; map by status.
			c.recordSuccess()
			appErr := withWire(mapError(resp.StatusCode, "", nil), resp.StatusCode, retryAfter, "", false)
			call.Error = appErr.Error()
			c.logCall(ctx, call)
			return false, nil, appErr
		}
		// 2xx with an unparseable body: provider fault.
		c.recordFailure()
		appErr := apperr.External(Provider, &ports.RegistrarCallError{
			HTTPStatus: resp.StatusCode, Message: "invalid response body: " + parseErr.Error(), Ambiguous: true, Err: parseErr,
		})
		call.Error = appErr.Error()
		c.logCall(ctx, call)
		return false, nil, appErr
	}

	// Transport-level success from here on.
	c.recordSuccess()

	status := resp.StatusCode
	if status < 400 && env.Success != nil && !*env.Success && len(raw) > 0 {
		status = http.StatusBadRequest // defensive: envelope explicitly disagrees with HTTP status
	}
	if status >= 400 {
		appErr := withWire(mapError(status, env.Message, env.Errors), resp.StatusCode, retryAfter, env.Message, false)
		call.Error = appErr.Error()
		c.logCall(ctx, call)
		return false, nil, appErr
	}

	call.Success = true
	c.logCall(ctx, call)

	if out != nil && len(env.Data) > 0 && !bytes.Equal(env.Data, []byte("null")) {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return false, nil, apperr.External(Provider, &ports.RegistrarCallError{
				HTTPStatus: resp.StatusCode, Message: "decode response data: " + err.Error(), Ambiguous: true, Err: err,
			})
		}
	}
	return false, env.Meta, nil
}

// logCall records the call without inheriting the request's cancellation (the
// integration log must be written even when the caller's context expired).
func (c *Client) logCall(ctx context.Context, call ports.IntegrationCall) {
	c.log.Log(context.WithoutCancel(ctx), call)
}

// balanceRE spots a refusal caused by the reseller's own money. RDash sends the
// first as a 422 and the second as a 500; neither is about the domain.
var balanceRE = regexp.MustCompile(`(?i)insufficient (reseller )?balance|billing failure`)

// mapError converts an RDash HTTP/envelope status into an apperr, attaching
// per-field validation details when the envelope carried an errors map. A
// balance problem is PAYMENT_REQUIRED, which the queue retries for hours.
func mapError(status int, message string, errs map[string][]string) *apperr.Error {
	if message == "" {
		message = http.StatusText(status)
	}
	msg := "rdash: " + message
	if balanceRE.MatchString(message) {
		return apperr.New(apperr.CodePaymentRequired, msg)
	}
	switch status {
	case http.StatusNotFound:
		return apperr.New(apperr.CodeNotFound, msg)
	case http.StatusConflict:
		return apperr.New(apperr.CodeConflict, msg)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return apperr.Validation(msg, fieldErrorsFrom(errs)...)
	case http.StatusUnauthorized, http.StatusForbidden:
		return apperr.New(apperr.CodeExternal, msg+" (check RDash credentials)")
	case http.StatusTooManyRequests:
		return apperr.New(apperr.CodeRateLimited, msg)
	default:
		return apperr.New(apperr.CodeExternal, msg)
	}
}

// fieldErrorsFrom converts a Dewabiz {field: [messages]} validation-error map
// into sorted (deterministic) apperr.FieldError details.
func fieldErrorsFrom(errs map[string][]string) []apperr.FieldError {
	if len(errs) == 0 {
		return nil
	}
	out := make([]apperr.FieldError, 0, len(errs))
	for field, msgs := range errs {
		if len(msgs) == 0 {
			continue
		}
		out = append(out, apperr.FieldError{Field: field, Message: msgs[0]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}

// withWire attaches the wire-level detail of a failed call (HTTP status,
// Retry-After, whether the registrar may have acted) as the apperr cause, so a
// caller such as the domain sniper can tell "taken" from "rate limited" from
// "maybe placed" without parsing messages. The apperr code/message callers
// already depend on are unchanged.
func withWire(appErr *apperr.Error, status int, retryAfter time.Duration, message string, ambiguous bool) *apperr.Error {
	if message == "" {
		message = http.StatusText(status)
	}
	return appErr.WithCause(&ports.RegistrarCallError{
		HTTPStatus: status, RetryAfter: retryAfter, Message: message, Ambiguous: ambiguous,
	})
}

// parseRetryAfter reads a Retry-After header as delta-seconds or an HTTP
// date; absent, malformed or already-past values yield zero.
func parseRetryAfter(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if h == "" {
		return 0
	}
	if secs, err := strconv.Atoi(h); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

// CacheCredentials wraps a credentials resolver with a short TTL cache. The
// shared adapter re-reads the registrar row and decrypts the API key on every
// HTTP call (an acceptable cost next to a slow external call); a hot retry
// loop would turn that into a database read per attempt, so the sniper's
// dedicated client resolves through this. Errors are not cached.
func CacheCredentials(resolve func(ctx context.Context) (Credentials, error), ttl time.Duration, clock ports.Clock) func(ctx context.Context) (Credentials, error) {
	if clock == nil {
		clock = sysClock{}
	}
	var (
		mu      sync.Mutex
		cached  Credentials
		expires time.Time
	)
	return func(ctx context.Context) (Credentials, error) {
		mu.Lock()
		defer mu.Unlock()
		now := clock.Now()
		if !expires.IsZero() && now.Before(expires) {
			return cached, nil
		}
		creds, err := resolve(ctx)
		if err != nil {
			return Credentials{}, err
		}
		cached, expires = creds, now.Add(ttl)
		return creds, nil
	}
}

// Circuit breaker (lite)

// checkBreaker fails fast with an EXTERNAL apperr while the breaker is open.
func (c *Client) checkBreaker() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.openUntil.IsZero() && c.clock.Now().Before(c.openUntil) {
		return apperr.New(apperr.CodeExternal, "rdash: circuit breaker open, failing fast").
			WithCause(&ports.RegistrarCallError{NotSent: true, Message: "circuit breaker open"})
	}
	return nil
}

// recordFailure counts a transport-level failure; reaching the threshold
// opens the breaker for the cooldown window.
func (c *Client) recordFailure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fails++
	if c.fails >= c.cfg.BreakerThreshold {
		c.openUntil = c.clock.Now().Add(c.cfg.BreakerCooldown)
	}
}

// recordSuccess resets the breaker after any healthy server response.
func (c *Client) recordSuccess() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fails = 0
	c.openUntil = time.Time{}
}

// Helpers

// resolveCredentials returns the effective reseller_id/api_key for one HTTP
// call: c.resolve's result when it succeeds, otherwise the static
// (env-sourced) Config values - logged as a warning so a credential lookup
// failure is never silently indistinguishable from "everything is fine."
func (c *Client) resolveCredentials(ctx context.Context) Credentials {
	fallback := Credentials{BaseURL: c.cfg.BaseURL, ResellerID: c.cfg.ResellerID, APIKey: c.cfg.APIKey}
	if c.resolve == nil {
		return fallback
	}
	creds, err := c.resolve(ctx)
	if err != nil {
		slog.Default().WarnContext(ctx, "rdash: resolve live credentials failed, using static fallback", "error", err)
		return fallback
	}
	creds.BaseURL = strings.TrimRight(creds.BaseURL, "/")
	return creds
}

func normalizeName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// parseDate parses a YYYY-MM-DD registrar date; empty input yields zero time.
func parseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(dateFormat, s)
	if err != nil {
		return time.Time{}, apperr.External(Provider, fmt.Errorf("invalid date %q: %w", s, err))
	}
	return t, nil
}

// parseRupiah parses a decimal-string IDR amount ("1013000.00") into whole
// rupiah, truncating any fractional part (CONTRACTS.md §0: money is int64
// whole rupiah, never floats).
func parseRupiah(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	whole := s
	if i := strings.IndexByte(s, '.'); i >= 0 {
		whole = s[:i]
	}
	v, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, apperr.External(Provider, fmt.Errorf("invalid balance %q: %w", s, err))
	}
	return v, nil
}

func atLeastOne(years int) int {
	if years < 1 {
		return 1
	}
	return years
}

// nopLogger discards integration calls (used when New receives a nil logger).
type nopLogger struct{}

func (nopLogger) Log(context.Context, ports.IntegrationCall) {}

// sysClock is the fallback ports.Clock.
type sysClock struct{}

func (sysClock) Now() time.Time { return time.Now() }
