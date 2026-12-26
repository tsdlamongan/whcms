// Package plugintest holds the checks a plugin must pass before it can ship with
// WHCMS. Call Gateway or Server from a test in the plugin's own package.
package plugintest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

// Gateway checks a payment gateway plugin. method is one of its channels, and
// settings returns a complete configuration for a gateway whose API is at apiURL.
func Gateway(t *testing.T, p plugin.GatewayPlugin, method string, settings func(apiURL string) plugin.Values) {
	t.Helper()
	for _, problem := range checkGateway(p, method, settings) {
		t.Error(problem)
	}
}

// Server checks a control panel plugin.
func Server(t *testing.T, p plugin.ServerPlugin) {
	t.Helper()
	for _, problem := range checkServer(p) {
		t.Error(problem)
	}
}

type problems []string

func (p *problems) add(format string, args ...any) { *p = append(*p, fmt.Sprintf(format, args...)) }

var name = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func (p *problems) describe(id, title string, about plugin.About) {
	if !name.MatchString(id) {
		p.add("ID %q: use lowercase letters, digits and _, starting with a letter", id)
	}
	if title == "" || about.Description == "" || about.Author == "" || !strings.HasPrefix(about.URL, "https://") {
		p.add("fill Name, About.Description, About.Author and an https About.URL: admins see them before they install")
	}
}

func (p *problems) fields(id string, fields []plugin.Field) {
	seen := map[string]bool{}
	for _, f := range fields {
		if !name.MatchString(f.Key) || seen[f.Key] || f.Label == "" {
			p.add("field %q: needs a label and a unique key of lowercase letters, digits and _", f.Key)
		}
		seen[f.Key] = true
		if f.Secret && f.Default != "" {
			p.add("field %q: a secret must not have a default", f.Key)
		}
		if prefix := strings.ToUpper(id) + "_"; f.Env != "" && !strings.HasPrefix(f.Env, prefix) {
			p.add("field %q: Env must start with %s, so that it never reads a setting of something else", f.Key, prefix)
		}
	}
}

// api is a gateway or panel that never gives a usable answer.
type api struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	body   string
	hits   int
}

var badAnswers = []struct {
	status int
	body   string
}{
	{http.StatusInternalServerError, ""},
	{http.StatusOK, "<html>maintenance</html>"},
	{http.StatusOK, "{}"},
	{http.StatusUnauthorized, "{}"},
}

func newAPI() *api {
	a := &api{status: http.StatusInternalServerError}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.hits++
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	return a
}

func (a *api) answer(status int, body string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status, a.body = status, body
}

func (a *api) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hits
}

type recorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *recorder) Log(_ context.Context, call plugin.IntegrationCall) {
	raw, _ := json.Marshal(call)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, string(raw))
}

func (p *problems) log(a *api, r *recorder, secrets map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a.count() > 0 && len(r.calls) == 0 {
		p.add("requests are not logged: send every call to Host.Log")
	}
	all := strings.Join(r.calls, "\n")
	for key, secret := range secrets {
		for _, line := range strings.Split(secret, "\n") {
			if line = strings.TrimSpace(line); line != "" && strings.Contains(all, line) {
				p.add("the secret %q ends up in the integration log", key)
				break
			}
		}
	}
}

type clock struct{}

func (clock) Now() time.Time { return time.Now() }

func forgedWebhooks(id, order string) map[string]*http.Request {
	post := func(contentType, body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/"+id, strings.NewReader(body))
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("X-Signature", "AAAA")
		r.Header.Set("X-Timestamp", time.Now().Format(time.RFC3339))
		return r
	}
	form := url.Values{"merchantOrderId": {order}, "amount": {"50000"}, "resultCode": {"00"}, "signature": {"AAAA"}}
	return map[string]*http.Request{
		"an empty body": post("application/json", ""),
		"a JSON body":   post("application/json", `{"order_id":"`+order+`","status":"paid","signature":"AAAA"}`),
		"a form body":   post("application/x-www-form-urlencoded", form.Encode()),
	}
}

func checkGateway(p plugin.GatewayPlugin, method string, settings func(apiURL string) plugin.Values) (out problems) {
	out.describe(p.ID, p.Name, p.About)
	out.fields(p.ID, p.Fields)

	a := newAPI()
	defer a.Close()
	log := &recorder{}
	values := plugin.Values{}
	for _, f := range p.Fields {
		values[f.Key] = f.Default
	}
	gw := p.New(plugin.Host{
		Config:      func(context.Context) (plugin.Values, error) { return values, nil },
		CallbackURL: a.URL + "/api/v1/webhooks/" + p.ID,
		Log:         log,
		Clock:       clock{},
	})
	ctx := context.Background()
	const order = "INV-2026-000001-01"

	if ms, err := gw.GetPaymentMethods(ctx, 50_000); err != nil || len(ms) > 0 {
		out.add("GetPaymentMethods must return nothing, without an error, while the plugin is not configured: got %d methods, error %v", len(ms), err)
	}
	refuseForged := func(state string) {
		for what, r := range forgedWebhooks(p.ID, order) {
			if _, err := gw.ParseWebhook(ctx, r); err == nil {
				out.add("ParseWebhook accepts %s with a forged signature while the plugin is %s", what, state)
			}
		}
	}
	refuseForged("not configured")

	values = settings(a.URL)
	refuseForged("configured")
	for _, bad := range badAnswers {
		a.answer(bad.status, bad.body)
		answer := fmt.Sprintf("the API answers %d %q", bad.status, bad.body)

		before := a.count()
		_, err := gw.CreateTransaction(ctx, plugin.CreateTxRequest{
			MerchantOrderID: order, Amount: 50_000, Method: method, ProductDetails: "Invoice", Email: "client@example.com",
			Phone: "081234567890", CustomerName: "Example Client", ReturnURL: "https://example.com/return",
			CallbackURL: a.URL, ExpiryMinutes: 60,
		})
		if err == nil && a.count() > before {
			out.add("CreateTransaction must return an error when %s", answer)
		}
		st, err := gw.CheckTransaction(ctx, plugin.TxRef{
			MerchantOrderID: order, Method: method,
			Created: plugin.CreateTxResult{Reference: "REF-1", VANumber: "8800123456789", Amount: 50_000},
		})
		if err == nil && (st == nil || st.StatusCode == plugin.TxStatusSuccess || st.StatusCode == plugin.TxStatusCancelled) {
			out.add("CheckTransaction must not call a payment paid or cancelled when %s: got %+v", answer, st)
		}
	}

	secrets := map[string]string{}
	for _, f := range p.Fields {
		if f.Secret {
			secrets[f.Key] = values[f.Key]
		}
	}
	out.log(a, log, secrets)
	return out
}

func checkServer(p plugin.ServerPlugin) (out problems) {
	out.describe(p.ID, p.Name, p.About)
	if p.Port < 1 || p.ClientURL == nil || !strings.HasPrefix(p.ClientURL("panel.example.com"), "https://") {
		out.add("set Port, and a ClientURL that returns an https address")
	}

	a := newAPI()
	defer a.Close()
	log := &recorder{}
	panel := p.New(plugin.Host{Log: log, Clock: clock{}})
	if panel.Name() != p.ID {
		out.add("Name() must return the plugin ID %q: got %q", p.ID, panel.Name())
	}

	host, portText, _ := strings.Cut(strings.TrimPrefix(a.URL, "http://"), ":")
	port, _ := strconv.Atoi(portText)
	s := plugin.ServerConfig{
		ID: 1, Name: "test", Module: plugin.ServerModuleName(p.ID), Hostname: host, Port: port,
		Username: "admin", Password: "panel-password-1234", APIToken: "panel-token-1234",
	}
	account := plugin.CreateAccountParams{
		Username: "example", Domain: "example.com", Password: "account-password-1234", Package: "basic",
		Email: "client@example.com", IP: "203.0.113.10",
	}
	ctx := context.Background()
	calls := map[string]func() error{
		"Create":         func() error { _, err := panel.Create(ctx, s, account); return err },
		"Suspend":        func() error { return panel.Suspend(ctx, s, account.Username, "overdue") },
		"Unsuspend":      func() error { return panel.Unsuspend(ctx, s, account.Username) },
		"Terminate":      func() error { return panel.Terminate(ctx, s, account.Username) },
		"ChangePackage":  func() error { return panel.ChangePackage(ctx, s, account.Username, "basic") },
		"ChangePassword": func() error { return panel.ChangePassword(ctx, s, account.Username, account.Password) },
		"EnsurePackage":  func() error { return panel.EnsurePackage(ctx, s, plugin.PackageSpec{Name: "basic"}) },
		"DeletePackage":  func() error { return panel.DeletePackage(ctx, s, "basic") },
		"PackageInUse":   func() error { _, err := panel.PackageInUse(ctx, s, "basic"); return err },
		"ListPackages":   func() error { _, err := panel.ListPackages(ctx, s); return err },
		"AccountInfo":    func() error { _, err := panel.AccountInfo(ctx, s, account.Username); return err },
		"TestConnection": func() error { _, err := panel.TestConnection(ctx, s); return err },
		"SSOURL":         func() error { _, err := panel.SSOURL(ctx, s, account.Username); return err },
	}
	for _, bad := range badAnswers {
		a.answer(bad.status, bad.body)
		for method, call := range calls {
			if call() == nil {
				out.add("%s must return an error when the panel answers %d %q", method, bad.status, bad.body)
			}
		}
	}
	out.log(a, log, map[string]string{
		"server password": s.Password, "API token": s.APIToken, "account password": account.Password,
	})
	return out
}
