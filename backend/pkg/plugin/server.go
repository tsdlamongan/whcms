package plugin

import (
	"context"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
)

// ServerConfig is the decrypted connection info for one provisioning server.
type ServerConfig struct {
	ID          int64
	Name        string
	Module      ServerModuleName
	Hostname    string
	Port        int
	Username    string
	Password    string // decrypted
	APIToken    string // decrypted
	UseSSL      bool
	Nameserver1 string
	Nameserver2 string
}

// CreateAccountParams are the inputs for creating a hosting account.
type CreateAccountParams struct {
	Username string
	Domain   string
	Password string
	Package  string
	Email    string
	IP       string
}

// Unlimited is the sentinel value for a PackageSpec limit meaning "no cap". Each
// adapter renders it in its own dialect (cPanel "unlimited", DirectAdmin u<field>=ON).
const Unlimited = domain.UnlimitedQty

// PackageSpec is the set of resource limits for a control-panel package. Limits
// is keyed by canonical knob; size values are in MB (already converted from the
// spec unit), count values are plain counts, and a value equal to Unlimited (-1)
// means no cap. A plugin skips the knobs its panel does not have.
type PackageSpec struct {
	Name            string                 // deterministic package name, e.g. "whcms_s123"
	FeatureList     string                 // cPanel only; "" defaults to "default"
	ShellAccess     bool                   // cPanel hasshell / DA ssh
	CGIAccess       bool                   // cPanel cgi / DA cgi
	TemplatePackage string                 // DirectAdmin only; existing DA package cloned for unmodeled long-tail fields (Git, WordPress, ClamAV, etc.) - cPanel needs no equivalent since FeatureList is a live WHM reference
	Limits          map[ProvisionKey]int64 // MB for size keys, count otherwise
}

// AccountResult is returned by ServerModule.Create.
type AccountResult struct {
	Username string
	Domain   string
	IP       string
	Meta     map[string]any
}

// AccountInfo is returned by ServerModule.AccountInfo.
type AccountInfo struct {
	Username  string
	Domain    string
	Package   string
	Suspended bool
	DiskUsed  int64 // MB
	DiskLimit int64 // MB
	Meta      map[string]any
}

// ServerInfo is the read-only server metadata returned by
// ServerModule.TestConnection. It validates connectivity and credentials
// WITHOUT touching a specific hosting account, and carries values the admin UI
// can auto-populate (nameservers, and - informationally - the panel version and
// server-reported hostname). Any field may be empty when the panel does not
// report it or the credentials lack the privilege to read it.
type ServerInfo struct {
	Version     string   // control-panel software version (e.g. WHM "11.134.0.45")
	Hostname    string   // server-reported hostname
	Nameservers []string // configured nameservers, in order (may be empty)
	Meta        map[string]any
}

// ServerPlugin describes a control panel to the core.
type ServerPlugin struct {
	ID    string // stored on every server and product: never change it
	Name  string
	About About
	Port  int // API port used when the admin leaves it blank
	// ClientURL is where a client logs in, for the welcome email.
	ClientURL func(hostname string) string
	New       func(Host) ServerModule
}

// ServerModule talks to one kind of control panel.
type ServerModule interface {
	Name() string
	// Create provisions a hosting account. Callers retrying a failed
	// provisioning job MUST treat a CONFLICT (account already exists) as
	// possibly the already-completed step of a prior attempt - call
	// AccountInfo and compare Domain before deciding whether it's safe to
	// proceed, since Create itself is not required to de-duplicate by
	Create(ctx context.Context, s ServerConfig, a CreateAccountParams) (*AccountResult, error)
	Suspend(ctx context.Context, s ServerConfig, username, reason string) error
	Unsuspend(ctx context.Context, s ServerConfig, username string) error
	Terminate(ctx context.Context, s ServerConfig, username string) error
	ChangePackage(ctx context.Context, s ServerConfig, username, pkg string) error
	ChangePassword(ctx context.Context, s ServerConfig, username, password string) error
	// EnsurePackage creates the package if absent or updates it to match spec.
	// It MUST be idempotent so provisioning jobs are safe to retry.
	EnsurePackage(ctx context.Context, s ServerConfig, spec PackageSpec) error
	// DeletePackage removes a package by name. A missing package is not an error.
	DeletePackage(ctx context.Context, s ServerConfig, name string) error
	// PackageInUse reports whether any hosting account currently on the panel
	// still uses the named package (cPanel `listaccts` searchtype=package;
	// DirectAdmin `CMD_API_SHOW_USERS` + per-user `CMD_API_SHOW_USER_CONFIG`).
	// Read-only, no side effects. It is the panel-side guard consulted before
	// DeletePackage: the DB-side sibling count cannot see accounts created
	// outside this app - or the same physical host registered as a second
	// servers row - so a shared dynamic package is only deleted once the panel
	// itself confirms no account references it.
	PackageInUse(ctx context.Context, s ServerConfig, name string) (bool, error)
	// ListPackages returns the hosting packages/plans currently defined on the
	// panel (cpanel `listpkgs`; DA `CMD_API_MANAGE_USER_PACKAGES` GET), so the
	// admin product form can pick an existing name instead of free-typing one.
	// Read-only, no side effects.
	ListPackages(ctx context.Context, s ServerConfig) ([]string, error)
	AccountInfo(ctx context.Context, s ServerConfig, username string) (*AccountInfo, error)
	// TestConnection verifies connectivity and credentials with a read-only
	// call that does NOT require an existing hosting account (WHM `version`;
	// DirectAdmin user listing) and returns server metadata for
	// auto-population. A non-nil error means the connection/credentials failed.
	TestConnection(ctx context.Context, s ServerConfig) (*ServerInfo, error)
	// SSOURL returns a one-time login URL (cPanel create_user_session; DA
	// login key URL) or an Unsupported error.
	SSOURL(ctx context.Context, s ServerConfig, username string) (string, error)
}
