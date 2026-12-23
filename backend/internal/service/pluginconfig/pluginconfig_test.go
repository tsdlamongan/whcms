package pluginconfig

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsdlamongan/whcms/backend/internal/ports/mocks"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

var fields = []plugin.Field{
	{Key: "code", Label: "Code", Required: true, Env: "ACME_CODE"},
	{Key: "mode", Label: "Mode", Default: "sandbox", Options: []plugin.Option{{Value: "sandbox"}, {Value: "production"}}},
	{Key: "channels", Label: "Channels", Multiple: true, Options: []plugin.Option{{Value: "QRIS"}, {Value: "BRI"}}},
	{Key: "key", Label: "Key", Required: true, Secret: true, Env: "ACME_KEY"},
}

func newStore(env map[string]string) (*Store, map[string]string, *mocks.MockSettingsRepo) {
	db := map[string]string{}
	repo := &mocks.MockSettingsRepo{
		GetStringFn: func(_ context.Context, key, def string) (string, error) {
			if v, ok := db[key]; ok {
				return v, nil
			}
			return def, nil
		},
		SetFn: func(_ context.Context, key string, v any) error { db[key] = v.(string); return nil },
	}
	return &Store{
		Settings: repo,
		Encryptor: &mocks.MockEncryptor{
			EncryptFn: func(s string) (string, error) { return "enc:" + s, nil },
			DecryptFn: func(s string) (string, error) { return strings.TrimPrefix(s, "enc:"), nil },
		},
		Env: func(k string) string { return env[k] },
	}, db, repo
}

func describe(t *testing.T, s *Store) map[string]FieldState {
	t.Helper()
	list, err := s.Describe(context.Background(), "gateway.acme", fields)
	require.NoError(t, err)
	out := map[string]FieldState{}
	for _, f := range list {
		out[f.Key] = f
	}
	return out
}

func TestStoredValueWinsOverEnvAndDefault(t *testing.T) {
	ctx := context.Background()
	s, db, _ := newStore(map[string]string{"ACME_CODE": "ENV1", "ACME_KEY": "env-key"})

	v, err := s.Values(ctx, "gateway.acme", fields)
	require.NoError(t, err)
	assert.Equal(t, plugin.Values{"code": "ENV1", "mode": "sandbox", "channels": "", "key": "env-key"}, v)
	st := describe(t, s)
	assert.Equal(t, "ENV1", st["code"].Value)
	assert.False(t, st["code"].Stored)
	assert.True(t, st["key"].Set)
	assert.False(t, st["key"].Stored, "only the environment has it")
	assert.Empty(t, st["key"].Value, "a secret is never shown")

	saved, err := s.Save(ctx, "gateway.acme", fields, map[string]string{"code": " D1 ", "mode": "production", "channels": "QRIS,BRI", "key": "db-key"})
	require.NoError(t, err)
	assert.Equal(t, []string{"code", "mode", "channels", "key"}, saved)
	assert.NotContains(t, db, "gateway.acme.key")
	assert.Equal(t, "enc:db-key", db["gateway.acme.key_enc"])
	v, err = s.Values(ctx, "gateway.acme", fields)
	require.NoError(t, err)
	assert.Equal(t, plugin.Values{"code": "D1", "mode": "production", "channels": "QRIS,BRI", "key": "db-key"}, v)

	// The form sends back what it shows: the environment must stay in charge.
	_, err = s.Save(ctx, "gateway.acme", fields, map[string]string{"code": "ENV1"})
	require.NoError(t, err)
	assert.Empty(t, db["gateway.acme.code"])

	// Left out: unchanged. Blank secret: cleared, back to the environment.
	_, err = s.Save(ctx, "gateway.acme", fields, map[string]string{"code": "D2"})
	require.NoError(t, err)
	assert.True(t, describe(t, s)["key"].Stored)
	_, err = s.Save(ctx, "gateway.acme", fields, map[string]string{"key": ""})
	require.NoError(t, err)
	v, err = s.Values(ctx, "gateway.acme", fields)
	require.NoError(t, err)
	assert.Equal(t, "env-key", v["key"])
}

func TestSaveRejectsInvalidValuesAndWritesNothing(t *testing.T) {
	for name, in := range map[string]map[string]string{
		"required":        {"code": " "},
		"unknown option":  {"code": "D1", "mode": "staging"},
		"unknown channel": {"code": "D1", "channels": "QRIS,NOPE"},
	} {
		t.Run(name, func(t *testing.T) {
			s, db, _ := newStore(nil)
			_, err := s.Save(context.Background(), "gateway.acme", fields, in)
			assert.Equal(t, apperr.CodeValidation, apperr.From(err).Code)
			assert.Empty(t, db)
		})
	}
}

func TestInstalled(t *testing.T) {
	ctx := context.Background()
	s, _, repo := newStore(nil)
	saved := map[string]any{}
	repo.SetFn = func(_ context.Context, key string, v any) error { saved[key] = v; return nil }
	repo.GetBoolFn = func(_ context.Context, key string, def bool) (bool, error) {
		if v, ok := saved[key]; ok {
			return v.(bool), nil
		}
		return def, nil
	}
	ok, err := s.Installed(ctx, KindGateway, "acme")
	require.NoError(t, err)
	assert.False(t, ok, "a new plugin waits for an admin")
	require.NoError(t, s.SetInstalled(ctx, KindGateway, "acme", true))
	ok, err = s.Installed(ctx, KindGateway, "acme")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = s.Installed(ctx, KindServer, "acme")
	require.NoError(t, err)
	assert.False(t, ok, "a panel with the same ID is another plugin")

	repo.GetBoolFn = func(context.Context, string, bool) (bool, error) { return true, errors.New("db down") }
	repo.SetFn = func(context.Context, string, any) error { return errors.New("db down") }
	ok, err = s.Installed(ctx, KindGateway, "acme")
	assert.Error(t, err)
	assert.False(t, ok)
	assert.Error(t, s.SetInstalled(ctx, KindGateway, "acme", true))
}

func TestStoreErrors(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	in := map[string]string{"code": "D1", "key": "k"}

	s, db, _ := newStore(nil)
	db["gateway.acme.key_enc"] = "x"
	s.Encryptor = &mocks.MockEncryptor{
		EncryptFn: func(string) (string, error) { return "", boom },
		DecryptFn: func(string) (string, error) { return "", boom },
	}
	_, err := s.Values(ctx, "gateway.acme", fields)
	require.ErrorIs(t, err, boom)
	_, err = s.Save(ctx, "gateway.acme", fields, in)
	require.ErrorIs(t, err, boom)

	s, _, repo := newStore(nil)
	repo.SetFn = func(context.Context, string, any) error { return boom }
	_, err = s.Save(ctx, "gateway.acme", fields, in)
	require.ErrorIs(t, err, boom)
	repo.GetStringFn = func(context.Context, string, string) (string, error) { return "", boom }
	_, err = s.Values(ctx, "gateway.acme", fields)
	require.ErrorIs(t, err, boom)
	for _, f := range fields {
		_, err = s.Describe(ctx, "gateway.acme", []plugin.Field{f})
		require.ErrorIs(t, err, boom)
	}
}
