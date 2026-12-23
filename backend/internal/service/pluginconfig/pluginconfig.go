// Package pluginconfig stores and validates the settings a plugin declares in
// its Fields. Keys are "<prefix>.<field>", with "_enc" added for secrets.
package pluginconfig

import (
	"context"
	"slices"
	"strings"

	"github.com/tsdlamongan/whcms/backend/internal/ports"
	"github.com/tsdlamongan/whcms/backend/pkg/apperr"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

// Store reads and writes plugin settings.
type Store struct {
	Settings  ports.SettingsRepo
	Encryptor ports.Encryptor
	Env       func(key string) string
}

// Plugin kinds, the first half of a plugin's reference.
const (
	KindGateway = "gateway"
	KindServer  = "server"
)

func installedKey(kind, id string) string { return "plugin." + kind + "." + id }

// Installed reports whether an admin has installed the plugin.
func (s *Store) Installed(ctx context.Context, kind, id string) (bool, error) {
	ok, err := s.Settings.GetBool(ctx, installedKey(kind, id), false)
	if err != nil {
		return false, apperr.Internal(err)
	}
	return ok, nil
}

// SetInstalled installs or uninstalls the plugin. Its settings are kept.
func (s *Store) SetInstalled(ctx context.Context, kind, id string, installed bool) error {
	if err := s.Settings.Set(ctx, installedKey(kind, id), installed); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// FieldState is a field as the admin form shows it. A secret's value never
// leaves the server: Set only says that one exists.
type FieldState struct {
	Key       string          `json:"key"`
	Label     string          `json:"label"`
	Help      string          `json:"help"`
	Required  bool            `json:"required"`
	Secret    bool            `json:"secret"`
	Multiline bool            `json:"multiline"`
	Multiple  bool            `json:"multiple"`
	Options   []plugin.Option `json:"options"`
	Value     string          `json:"value"`
	Set       bool            `json:"set"`
	Stored    bool            `json:"stored"` // saved here, not only in the environment
}

func key(prefix string, f plugin.Field) string {
	if f.Secret {
		return prefix + "." + f.Key + "_enc"
	}
	return prefix + "." + f.Key
}

func (s *Store) fallback(f plugin.Field) string {
	if f.Env != "" {
		if v := s.Env(f.Env); v != "" {
			return v
		}
	}
	return f.Default
}

// Values returns the settings in effect: the stored value, else the
// environment, else the default.
func (s *Store) Values(ctx context.Context, prefix string, fields []plugin.Field) (plugin.Values, error) {
	out := make(plugin.Values, len(fields))
	for _, f := range fields {
		v, err := s.Settings.GetString(ctx, key(prefix, f), "")
		if err != nil {
			return nil, err
		}
		if v != "" && f.Secret {
			if v, err = s.Encryptor.Decrypt(v); err != nil {
				return nil, err
			}
		}
		if v == "" {
			v = s.fallback(f)
		}
		out[f.Key] = v
	}
	return out, nil
}

// Describe returns the fields and their values in effect for the admin form,
// secrets masked.
func (s *Store) Describe(ctx context.Context, prefix string, fields []plugin.Field) ([]FieldState, error) {
	out := make([]FieldState, 0, len(fields))
	for _, f := range fields {
		st := FieldState{
			Key: f.Key, Label: f.Label, Help: f.Help, Required: f.Required,
			Secret: f.Secret, Multiline: f.Multiline, Multiple: f.Multiple, Options: f.Options,
		}
		if f.Secret {
			enc, err := s.Settings.GetString(ctx, key(prefix, f), "")
			if err != nil {
				return nil, apperr.Internal(err)
			}
			st.Stored = enc != ""
			st.Set = st.Stored || s.fallback(f) != ""
		} else {
			v, err := s.Settings.GetString(ctx, key(prefix, f), "")
			if err != nil {
				return nil, apperr.Internal(err)
			}
			st.Stored = v != ""
			if !st.Stored {
				v = s.fallback(f)
			}
			st.Value, st.Set = v, v != ""
		}
		out = append(out, st)
	}
	return out, nil
}

// Save validates and stores the given values and returns the keys it wrote.
// Fields missing from in keep their value; a blank secret clears it.
func (s *Store) Save(ctx context.Context, prefix string, fields []plugin.Field, in map[string]string) ([]string, error) {
	var details []apperr.FieldError
	values := map[string]string{}
	for _, f := range fields {
		v, ok := in[f.Key]
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if msg := check(f, v); msg != "" {
			details = append(details, apperr.FieldError{Field: f.Key, Message: msg})
		}
		if !f.Secret && v == s.fallback(f) {
			v = "" // the form shows the environment's value; saving it must not pin it
		}
		values[key(prefix, f)] = v
	}
	if len(details) > 0 {
		return nil, apperr.Validation(details[0].Message, details...)
	}

	var saved []string
	for _, f := range fields {
		k := key(prefix, f)
		v, ok := values[k]
		if !ok {
			continue
		}
		if f.Secret && v != "" {
			enc, err := s.Encryptor.Encrypt(v)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			v = enc
		}
		if err := s.Settings.Set(ctx, k, v); err != nil {
			return nil, apperr.Internal(err)
		}
		saved = append(saved, f.Key)
	}
	return saved, nil
}

func check(f plugin.Field, v string) string {
	if v == "" {
		if f.Required && !f.Secret {
			return f.Label + " is required"
		}
		return ""
	}
	if len(f.Options) == 0 {
		return ""
	}
	chosen := []string{v}
	if f.Multiple {
		chosen = strings.Split(v, ",")
	}
	for _, c := range chosen {
		if !slices.ContainsFunc(f.Options, func(o plugin.Option) bool { return o.Value == c }) {
			return f.Label + " has an unknown choice: " + c
		}
	}
	return ""
}
