package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"

	"github.com/tsdlamongan/whcms/backend/internal/domain"
	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/internal/service/settings"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seededRepo() *mocks.MockSettingsRepo {
	store := map[string]json.RawMessage{
		"company.name":             json.RawMessage(`"WHCMS"`),
		"billing.tax_rate":         json.RawMessage(`11`),
		"billing.tax_enabled":      json.RawMessage(`false`),
		"billing.reminder_days":    json.RawMessage(`[7,3,1]`),
		"billing.invoice_due_days": json.RawMessage(`3`),
	}
	return &mocks.MockSettingsRepo{
		AllFn: func(ctx context.Context) ([]domain.Setting, error) {
			// Deterministic order: sorted keys, reflecting whatever is
			// currently in store (including keys added via Set), so tests
			// that Update() a new key and then re-read via Grouped() see it.
			keys := make([]string, 0, len(store))
			for k := range store {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			out := make([]domain.Setting, 0, len(store))
			for _, k := range keys {
				out = append(out, domain.Setting{Key: k, Value: store[k]})
			}
			return out, nil
		},
		SetFn: func(ctx context.Context, key string, value any) error {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			store[key] = raw
			return nil
		},
	}
}

func TestGrouped(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	got, err := svc.Grouped(context.Background())
	require.NoError(t, err)

	assert.Equal(t, "WHCMS", got["company"]["name"])
	assert.Equal(t, float64(11), got["billing"]["tax_rate"])
	assert.Equal(t, false, got["billing"]["tax_enabled"])
	assert.Equal(t, []any{float64(7), float64(3), float64(1)}, got["billing"]["reminder_days"])
}

func TestTaxConfig(t *testing.T) {
	t.Run("reads effective settings", func(t *testing.T) {
		repo := &mocks.MockSettingsRepo{
			GetBoolFn: func(ctx context.Context, key string, def bool) (bool, error) {
				switch key {
				case "billing.tax_enabled":
					return true, nil
				case "billing.tax_inclusive":
					return true, nil
				}
				return def, nil
			},
			GetJSONFn: func(ctx context.Context, key string, out any) error {
				if key == "billing.tax_rate" {
					*(out.(*float64)) = 8.5
				}
				return nil
			},
		}
		svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		got := svc.TaxConfig(context.Background())
		assert.Equal(t, settings.PublicTaxConfig{Enabled: true, Rate: 8.5, Inclusive: true}, got)
	})

	t.Run("defaults when nothing set", func(t *testing.T) {
		svc := settings.New(&mocks.MockSettingsRepo{}, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		got := svc.TaxConfig(context.Background())
		assert.Equal(t, settings.PublicTaxConfig{Enabled: false, Rate: 11, Inclusive: false}, got)
	})

	t.Run("degrades to defaults on read error instead of failing", func(t *testing.T) {
		repo := &mocks.MockSettingsRepo{
			GetBoolFn: func(ctx context.Context, key string, def bool) (bool, error) {
				return def, errors.New("db down")
			},
			GetJSONFn: func(ctx context.Context, key string, out any) error {
				return errors.New("db down")
			},
		}
		svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		got := svc.TaxConfig(context.Background())
		assert.Equal(t, settings.PublicTaxConfig{Enabled: false, Rate: 11, Inclusive: false}, got)
	})
}

func TestRequireEmailVerification(t *testing.T) {
	t.Run("reads the stored setting", func(t *testing.T) {
		repo := &mocks.MockSettingsRepo{
			GetBoolFn: func(ctx context.Context, key string, def bool) (bool, error) {
				if key == "security.require_email_verification" {
					return false, nil
				}
				return def, nil
			},
		}
		svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		assert.False(t, svc.RequireEmailVerification(context.Background()))
	})

	t.Run("defaults to true when unset or on read error", func(t *testing.T) {
		svc := settings.New(&mocks.MockSettingsRepo{}, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		assert.True(t, svc.RequireEmailVerification(context.Background()))

		failing := &mocks.MockSettingsRepo{
			GetBoolFn: func(ctx context.Context, key string, def bool) (bool, error) {
				return def, errors.New("db down")
			},
		}
		svc = settings.New(failing, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
		assert.True(t, svc.RequireEmailVerification(context.Background()))
	})
}

func TestGroupedRepoError(t *testing.T) {
	repo := &mocks.MockSettingsRepo{
		AllFn: func(ctx context.Context) ([]domain.Setting, error) {
			return nil, errors.New("db down")
		},
	}
	svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	_, err := svc.Grouped(context.Background())
	var ae *apperr.Error
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, apperr.CodeInternal, ae.Code)
}

func TestUpdateHappyPath(t *testing.T) {
	repo := seededRepo()
	audit := &mocks.MockAuditLogger{}
	svc := settings.New(repo, &mocks.MockTxManager{}, audit)

	err := svc.Update(context.Background(), 42, map[string]any{
		"company.name":          "Hosting Kita",
		"billing.tax_enabled":   true,
		"billing.tax_rate":      float64(11),
		"billing.reminder_days": []any{float64(7), float64(1)},
	})
	require.NoError(t, err)

	// Persisted.
	got, err := svc.Grouped(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "Hosting Kita", got["company"]["name"])
	assert.Equal(t, true, got["billing"]["tax_enabled"])

	// Audited with before/after.
	require.Len(t, audit.Entries, 1)
	entry := audit.Entries[0]
	assert.Equal(t, int64(42), entry.ActorUserID)
	assert.Equal(t, "settings.update", entry.Action)
	before := entry.Before.(map[string]any)
	assert.Equal(t, "WHCMS", before["company.name"])
	after := entry.After.(map[string]any)
	assert.Equal(t, "Hosting Kita", after["company.name"])
}

func TestUpdateRejectsUnknownKey(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	err := svc.Update(context.Background(), 1, map[string]any{"hack.the.planet": true})
	var ae *apperr.Error
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, apperr.CodeValidation, ae.Code)
	require.Len(t, ae.Details, 1)
	assert.Equal(t, "hack.the.planet", ae.Details[0].Field)
	assert.Equal(t, "unknown settings key", ae.Details[0].Message)
}

func TestUpdateRejectsWrongTypes(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	tests := []struct {
		key string
		val any
		msg string
	}{
		{"company.name", 42, "must be a string"},
		{"billing.tax_enabled", "yes", "must be a boolean"},
		{"billing.tax_rate", "eleven", "must be a number"},
		{"billing.invoice_due_days", 3.5, "must be an integer"},
		{"billing.reminder_days", []any{float64(7), "x"}, "must be a list of integers"},
		{"billing.reminder_days", "7,3,1", "must be a list of integers"},
		{"tickets.allowed_extensions", []any{1}, "must be a list of strings"},
	}
	for _, tt := range tests {
		err := svc.Update(context.Background(), 1, map[string]any{tt.key: tt.val})
		var ae *apperr.Error
		require.True(t, errors.As(err, &ae), "%s=%v", tt.key, tt.val)
		require.Len(t, ae.Details, 1)
		assert.Equal(t, tt.msg, ae.Details[0].Message, "%s=%v", tt.key, tt.val)
	}
}

func TestUpdateAndReadNewlyWhitelistedKeys(t *testing.T) {
	repo := seededRepo()
	svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})

	err := svc.Update(context.Background(), 1, map[string]any{
		"fraud.max_orders_per_day":     float64(5),
		"fraud.email_domain_blacklist": []any{"mailinator.com", "example.test"},
		"domains.default_nameservers":  []any{"ns1.example.id", "ns2.example.id"},
		"billing.proforma_enabled":     true,
	})
	require.NoError(t, err)

	got, err := svc.Grouped(context.Background())
	require.NoError(t, err)
	assert.Equal(t, float64(5), got["fraud"]["max_orders_per_day"])
	assert.Equal(t, []any{"mailinator.com", "example.test"}, got["fraud"]["email_domain_blacklist"])
	assert.Equal(t, []any{"ns1.example.id", "ns2.example.id"}, got["domains"]["default_nameservers"])
	assert.Equal(t, true, got["billing"]["proforma_enabled"])
}

func TestUpdateRejectsWrongTypesForNewKeys(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	tests := []struct {
		key string
		val any
		msg string
	}{
		{"fraud.max_orders_per_day", "ten", "must be an integer"},
		{"fraud.email_domain_blacklist", []any{1}, "must be a list of strings"},
		{"domains.default_nameservers", "ns1.example.id", "must be a list of strings"},
		{"billing.proforma_enabled", "yes", "must be a boolean"},
	}
	for _, tt := range tests {
		err := svc.Update(context.Background(), 1, map[string]any{tt.key: tt.val})
		var ae *apperr.Error
		require.True(t, errors.As(err, &ae), "%s=%v", tt.key, tt.val)
		require.Len(t, ae.Details, 1)
		assert.Equal(t, tt.msg, ae.Details[0].Message, "%s=%v", tt.key, tt.val)
	}
}

func TestGatewayDuitkuKeysRemainUnwhitelisted(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	err := svc.Update(context.Background(), 1, map[string]any{"gateway.duitku.merchant_code": "DEMO"})
	var ae *apperr.Error
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, apperr.CodeValidation, ae.Code)
	assert.Equal(t, "unknown settings key", ae.Details[0].Message)
}

func TestUpdateAcceptsTypedSlices(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	err := svc.Update(context.Background(), 1, map[string]any{
		"billing.reminder_days":      []int{7, 3, 1},
		"tickets.allowed_extensions": []string{"jpg", "pdf"},
	})
	assert.NoError(t, err)
}

func TestUpdateEmpty(t *testing.T) {
	svc := settings.New(seededRepo(), &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	err := svc.Update(context.Background(), 1, map[string]any{})
	var ae *apperr.Error
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, apperr.CodeValidation, ae.Code)
}

func TestUpdateRunsInsideTx(t *testing.T) {
	repo := seededRepo()
	txCalled := false
	tx := &mocks.MockTxManager{
		WithinTxFn: func(ctx context.Context, fn func(ctx context.Context) error) error {
			txCalled = true
			return fn(ctx)
		},
	}
	svc := settings.New(repo, tx, &mocks.MockAuditLogger{})
	require.NoError(t, svc.Update(context.Background(), 1, map[string]any{"company.name": "X"}))
	assert.True(t, txCalled)
}

func TestUpdateSetFailureIsInternalAndNotAudited(t *testing.T) {
	repo := seededRepo()
	repo.SetFn = func(ctx context.Context, key string, value any) error {
		return errors.New("write failed")
	}
	audit := &mocks.MockAuditLogger{}
	svc := settings.New(repo, &mocks.MockTxManager{}, audit)

	err := svc.Update(context.Background(), 1, map[string]any{"company.name": "X"})
	var ae *apperr.Error
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, apperr.CodeInternal, ae.Code)
	assert.Empty(t, audit.Entries, "failed update must not be audited")
}

func TestCompanyLogoMustBeAURL(t *testing.T) {
	repo := seededRepo()
	repo.GetStringFn = func(_ context.Context, key, _ string) (string, error) { return "value of " + key, nil }
	svc := settings.New(repo, &mocks.MockTxManager{}, &mocks.MockAuditLogger{})
	ctx := context.Background()
	for _, bad := range []string{"logo.png", "/logo.png", "javascript:alert(1)", "data:image/png;base64,AA", "https://"} {
		assert.Error(t, svc.Update(ctx, 1, map[string]any{"company.logo_url": bad}), bad)
	}
	require.NoError(t, svc.Update(ctx, 1, map[string]any{"company.logo_url": "https://cdn.example/logo.png"}))
	name, logo := svc.Company(ctx)
	assert.Equal(t, "value of company.name", name)
	assert.Equal(t, "value of company.logo_url", logo)
	require.NoError(t, svc.Update(ctx, 1, map[string]any{"company.logo_url": ""}))
}

func ptr(f float64) *float64 { return &f }

func TestRateFor(t *testing.T) {
	on := settings.PublicTaxConfig{Enabled: true, Rate: 11}
	assert.InDelta(t, 11, on.RateFor(nil), 0, "no override follows the global rate")
	assert.InDelta(t, 0, on.RateFor(ptr(0)), 0, "0 is exempt, not unset")
	assert.InDelta(t, 1.1, on.RateFor(ptr(1.1)), 0)

	off := settings.PublicTaxConfig{Rate: 11}
	assert.InDelta(t, 0, off.RateFor(ptr(11)), 0, "tax disabled beats an override")

	assert.InDelta(t, 0, settings.PublicTaxConfig{Enabled: true, Rate: -5}.RateFor(nil), 0)
	assert.InDelta(t, 11, settings.PublicTaxConfig{Enabled: true}.RateFor(ptr(11)), 0, "only some TLDs taxed")
}

func TestLoadTaxErrors(t *testing.T) {
	for _, failing := range []string{"billing.tax_enabled", "billing.tax_rate", "billing.tax_inclusive"} {
		t.Run(failing, func(t *testing.T) {
			fail := func(key string) error {
				if key == failing {
					return errors.New("db down")
				}
				return nil
			}
			_, err := settings.LoadTax(context.Background(), &mocks.MockSettingsRepo{
				GetBoolFn: func(_ context.Context, key string, def bool) (bool, error) { return def, fail(key) },
				GetJSONFn: func(_ context.Context, key string, _ any) error { return fail(key) },
			})
			require.Error(t, err)
			assert.Equal(t, apperr.CodeInternal, apperr.From(err).Code)
		})
	}
}

func TestDomainTaxRate(t *testing.T) {
	ctx := context.Background()
	repo := func(p *domain.TLDPricing, err error) *mocks.MockTLDPricingRepo {
		return &mocks.MockTLDPricingRepo{GetByTLDFn: func(_ context.Context, tld string) (*domain.TLDPricing, error) {
			assert.Equal(t, "my.id", tld)
			return p, err
		}}
	}

	rate, err := settings.DomainTaxRate(ctx, repo(&domain.TLDPricing{TaxRate: ptr(0)}, nil), &domain.Domain{Name: "Toko.my.id"})
	require.NoError(t, err)
	require.NotNil(t, rate)
	assert.Zero(t, *rate)

	for name, r := range map[string]*mocks.MockTLDPricingRepo{
		"no rate of its own": repo(&domain.TLDPricing{}, nil),
		"no longer priced":   repo(nil, apperr.NotFound("tld pricing")),
		"repo returned nil":  repo(nil, nil),
	} {
		rate, err := settings.DomainTaxRate(ctx, r, &domain.Domain{Name: "toko.my.id"})
		require.NoError(t, err, name)
		assert.Nil(t, rate, name)
	}

	_, err = settings.DomainTaxRate(ctx, repo(nil, errors.New("db down")), &domain.Domain{Name: "toko.my.id"})
	assert.Error(t, err, "a failed lookup must not silently charge the global rate")

	rate, err = settings.DomainTaxRate(ctx, nil, &domain.Domain{Name: "toko.my.id", TaxRate: ptr(5)})
	require.NoError(t, err)
	assert.InDelta(t, 5, *rate, 0, "the domain's own rate wins over its TLD")
}

type productTaxRates func(id int64) (*float64, error)

func (f productTaxRates) TaxRate(_ context.Context, id int64) (*float64, error) { return f(id) }

func TestServiceTaxRate(t *testing.T) {
	ctx := context.Background()
	products := productTaxRates(func(id int64) (*float64, error) {
		assert.EqualValues(t, 5, id)
		return ptr(11), nil
	})

	rate, err := settings.ServiceTaxRate(ctx, products, &domain.Service{ProductID: 5})
	require.NoError(t, err)
	assert.InDelta(t, 11, *rate, 0)

	rate, err = settings.ServiceTaxRate(ctx, products, &domain.Service{ProductID: 5, TaxRate: ptr(0)})
	require.NoError(t, err)
	assert.Zero(t, *rate, "the service's own rate wins over its product")

	failing := productTaxRates(func(int64) (*float64, error) { return nil, errors.New("db down") })
	_, err = settings.ServiceTaxRate(ctx, failing, &domain.Service{ProductID: 5})
	assert.Error(t, err, "a failed lookup must not silently charge the global rate")
}
