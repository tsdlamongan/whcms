package plugintest

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

// careless is a gateway that breaks every rule: it trusts any webhook, reads a
// broken answer as paid, and logs its key or nothing at all.
type careless struct {
	host   plugin.Host
	silent bool
}

func (g careless) GetPaymentMethods(context.Context, int64) ([]plugin.PaymentMethod, error) {
	return []plugin.PaymentMethod{{Code: "QRIS"}}, nil
}

func (g careless) call(ctx context.Context) {
	v, _ := g.host.Config(ctx)
	if resp, err := http.Get(v["url"]); err == nil { //nolint:gosec,noctx
		_ = resp.Body.Close()
	}
	if !g.silent {
		g.host.Log.Log(ctx, plugin.IntegrationCall{Request: v})
	}
}

func (g careless) CreateTransaction(ctx context.Context, _ plugin.CreateTxRequest) (*plugin.CreateTxResult, error) {
	g.call(ctx)
	return &plugin.CreateTxResult{}, nil
}

func (g careless) CheckTransaction(ctx context.Context, _ plugin.TxRef) (*plugin.TxStatus, error) {
	g.call(ctx)
	return &plugin.TxStatus{StatusCode: plugin.TxStatusSuccess}, nil
}

func (g careless) ParseWebhook(context.Context, *http.Request) (*plugin.WebhookEvent, error) {
	return &plugin.WebhookEvent{}, nil
}

func wants(t *testing.T, got problems, want ...string) {
	t.Helper()
	all := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("missing problem %q in:\n%s", w, all)
		}
	}
}

func TestCarelessGatewayIsCaught(t *testing.T) {
	p := plugin.GatewayPlugin{
		ID: "Acme",
		Fields: []plugin.Field{
			{Key: "url", Label: "URL", Env: "DATABASE_URL"}, {Key: "url"},
			{Key: "key", Label: "Key", Secret: true, Default: "demo"},
		},
		New: func(h plugin.Host) plugin.PaymentGateway { return careless{host: h} },
	}
	settings := func(apiURL string) plugin.Values { return plugin.Values{"url": apiURL, "key": "acme-secret-key"} }
	wants(t, checkGateway(p, "QRIS", settings),
		`ID "Acme"`, "fill Name", "unique key", "must not have a default", "Env must start with ACME_",
		"while the plugin is not configured: got 1 methods", "forged signature while the plugin is not configured",
		"a JSON body with a forged signature while the plugin is configured",
		"CreateTransaction must return an error", "must not call a payment paid", `secret "key" ends up in the integration log`)

	p.New = func(h plugin.Host) plugin.PaymentGateway { return careless{host: h, silent: true} }
	wants(t, checkGateway(p, "QRIS", settings), "requests are not logged")
}

// optimist reports success for everything it did not do.
type optimist struct {
	plugin.ServerModule
	log plugin.IntegrationLogger
}

var errPanel = errors.New("panel down")

func (optimist) Name() string { return "other" }
func (o optimist) Create(ctx context.Context, s plugin.ServerConfig, _ plugin.CreateAccountParams) (*plugin.AccountResult, error) {
	o.log.Log(ctx, plugin.IntegrationCall{Request: s})
	return &plugin.AccountResult{}, nil
}
func (optimist) Suspend(context.Context, plugin.ServerConfig, string, string) error { return errPanel }
func (optimist) Unsuspend(context.Context, plugin.ServerConfig, string) error       { return errPanel }
func (optimist) Terminate(context.Context, plugin.ServerConfig, string) error       { return errPanel }
func (optimist) ChangePackage(context.Context, plugin.ServerConfig, string, string) error {
	return errPanel
}
func (optimist) ChangePassword(context.Context, plugin.ServerConfig, string, string) error {
	return errPanel
}
func (optimist) EnsurePackage(context.Context, plugin.ServerConfig, plugin.PackageSpec) error {
	return errPanel
}
func (optimist) DeletePackage(context.Context, plugin.ServerConfig, string) error { return errPanel }
func (optimist) PackageInUse(context.Context, plugin.ServerConfig, string) (bool, error) {
	return false, nil
}
func (optimist) ListPackages(context.Context, plugin.ServerConfig) ([]string, error) {
	return nil, errPanel
}
func (optimist) AccountInfo(context.Context, plugin.ServerConfig, string) (*plugin.AccountInfo, error) {
	return nil, errPanel
}
func (optimist) TestConnection(context.Context, plugin.ServerConfig) (*plugin.ServerInfo, error) {
	return nil, errPanel
}
func (optimist) SSOURL(context.Context, plugin.ServerConfig, string) (string, error) {
	return "", errPanel
}

func TestOptimisticPanelIsCaught(t *testing.T) {
	got := checkServer(plugin.ServerPlugin{ID: "acme", Name: "Acme", New: func(h plugin.Host) plugin.ServerModule {
		return optimist{log: h.Log}
	}})
	wants(t, got, "fill Name", "set Port", "Name() must return the plugin ID", "Create must return an error",
		"PackageInUse must return an error", `secret "server password" ends up`, `secret "API token" ends up`)
	if strings.Contains(strings.Join(got, "\n"), "Suspend must") {
		t.Error("Suspend did return an error")
	}
}
