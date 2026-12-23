// Package plugin is the public contract for WHCMS plugins: payment gateways,
// control panels and registrars. Plugins are Go packages compiled into the
// binary; docs/PLUGINS.md shows how to write one.
package plugin

import (
	"context"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
)

// Field is one setting of a plugin. The admin form, storage, encryption and
// validation all follow from it.
type Field struct {
	Key       string // snake_case, unique in the plugin; never change it
	Label     string
	Help      string
	Required  bool
	Secret    bool     // stored encrypted, never sent back to the browser
	Multiline bool     // textarea, for values such as PEM keys
	Options   []Option // limits the value to these choices
	Multiple  bool     // with Options: any number of them, joined with commas
	Default   string
	Env       string // environment variable used while the setting is empty
}

// Option is one choice of a Field.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// About is what the admin area shows about a plugin on Setup → Plugins.
type About struct {
	Description string // one sentence: what it adds
	Author      string
	URL         string // documentation or source code, https
}

// Values are a plugin's settings by Field.Key, secrets decrypted.
type Values map[string]string

// Host is what the core gives a plugin when it starts.
type Host struct {
	// Config returns the live settings. Call it for every request: admins can
	// change them without a restart.
	Config      func(ctx context.Context) (Values, error)
	CallbackURL string // where the gateway must send its webhooks
	// SkipTLSVerify is the operator's choice to accept self-signed panel certificates.
	SkipTLSVerify bool
	Log           IntegrationLogger
	Clock         Clock
}

// IntegrationCall describes one external API call for logging.
type IntegrationCall struct {
	Provider   string
	Endpoint   string
	Method     string
	StatusCode int
	Success    bool
	LatencyMS  int64
	// The core masks the values of the plugin's Secret fields, and keys such as
	// "password" or "signature". Mask any other secret yourself (pkg/redact).
	Request  any
	Response any
	Error    string
}

// IntegrationLogger records external API calls (implemented over IntegrationLogRepo).
type IntegrationLogger interface {
	Log(ctx context.Context, call IntegrationCall)
}

// Clock abstracts time.Now for testability. Inject everywhere time matters.
type Clock interface {
	Now() time.Time
}

// Shared vocabulary of the core.
type (
	ServerModuleName   = domain.ServerModuleName
	ProvisionKey       = domain.ProvisionKey
	DomainVerification = domain.DomainVerification
)

const (
	SpecDisk          = domain.SpecDisk
	SpecBandwidth     = domain.SpecBandwidth
	SpecAddonDomains  = domain.SpecAddonDomains
	SpecSubdomains    = domain.SpecSubdomains
	SpecParkedDomains = domain.SpecParkedDomains
	SpecEmailAccounts = domain.SpecEmailAccounts
	SpecDatabases     = domain.SpecDatabases
	SpecFTPAccounts   = domain.SpecFTPAccounts
)

const (
	VerificationNone               = domain.VerificationNone
	VerificationWaiting            = domain.VerificationWaiting
	VerificationVerifying          = domain.VerificationVerifying
	VerificationDocumentValidating = domain.VerificationDocumentValidating
	VerificationActive             = domain.VerificationActive
)
