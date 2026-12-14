package main

import (
	"context"
	"io/fs"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/assets"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// TestUserOnlyPluginsSkipOrganizations verifies that every registered
// plugin whose metadata.yml does not list `organization` in `supports`
// skips an organization with plugins.SkipReasonOrganization, records no
// error and logs one warning with that reason.
func TestUserOnlyPluginsSkipOrganizations(t *testing.T) {
	t.Parallel()
	var userOnly []string
	for name, supports := range pluginSupports(t) {
		if slices.Contains(supports, "user") && !slices.Contains(supports, "organization") {
			userOnly = append(userOnly, name)
		}
	}
	if len(userOnly) == 0 {
		t.Fatal("no user-only plugin found; the metadata lookup is broken")
	}

	for _, name := range userOnly {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plugin, _ := plugins.Get(name)
			var logs strings.Builder
			pc := &plugins.PluginContext{
				Inputs:   map[string]any{"user": "octo-org", "plugin_" + name: true},
				Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
				Data:     plugins.NewData(),
				Provider: organizationProvider(),
			}
			out, err := plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := skippedReason(t, out); got != plugins.SkipReasonOrganization {
				t.Errorf("SkippedReason = %q, want %q", got, plugins.SkipReasonOrganization)
			}
			if errs := pc.Data.SnapshotErrors(); len(errs) > 0 {
				t.Errorf("recorded errors for an organization: %v", errs)
			}
			want := `level=WARN msg="` + plugins.SkipReasonOrganization + `" plugin=` + name
			if strings.Count(logs.String(), "level=WARN") != 1 || !strings.Contains(logs.String(), want) {
				t.Errorf("want one warning %q, logged:\n%s", want, logs.String())
			}
		})
	}
}

// TestDisabledPluginsLogNoModeSkip verifies that every registered
// plugin checks its plugin_<slug> gate before its mode gates: disabled,
// it skips with plugins.SkipReasonDisabled and logs nothing, even in
// the repository template or for an organization, where an enabled
// user-only plugin warns.
func TestDisabledPluginsLogNoModeSkip(t *testing.T) {
	t.Parallel()
	for name := range pluginSupports(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plugin, _ := plugins.Get(name)
			var logs strings.Builder
			data := plugins.NewData()
			data.SetRepo(&plugins.Repo{Owner: "octo-org", Name: "hello-world"})
			pc := &plugins.PluginContext{
				Inputs:   map[string]any{"user": "octo-org"},
				Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
				Data:     data,
				Provider: organizationProvider(),
			}
			out, err := plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			// header and base carry no Skipped field and render nothing
			// when disabled; every other plugin reports the disabled skip.
			if hasSkipFields(out) {
				if reason, skipped := resultSkip(out); !skipped || reason != plugins.SkipReasonDisabled {
					t.Errorf("Skipped = %v, SkippedReason = %q; want true, %q", skipped, reason, plugins.SkipReasonDisabled)
				}
			}
			if logs.Len() != 0 {
				t.Errorf("disabled plugin logged:\n%s", logs.String())
			}
		})
	}
}

// pluginSupports maps each registered plugin to the `supports` list of
// its metadata.yml. A sub-mode such as languages.indepth shares its
// plugin's metadata.yml and gate, so it is left out.
func pluginSupports(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := plugins.Each(func(name string, _ plugins.Plugin) error {
		if strings.Contains(name, ".") {
			return nil
		}
		raw, err := fs.ReadFile(assets.FS(), "plugins/"+name+"/metadata.yml")
		if err != nil {
			return err
		}
		meta, err := metadata.Parse(raw, false)
		if err != nil {
			return err
		}
		out[name] = meta.Supports
		return nil
	})
	if err != nil {
		t.Fatalf("read plugin metadata: %v", err)
	}
	return out
}

// organizationProvider is a provider whose profile is an organization.
func organizationProvider() plugins.Provider {
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{
			Kind:         plugins.ProfileKindOrganization,
			Organization: &plugins.Organization{Login: "octo-org"},
		}, nil
	}
	return mock
}

// skippedReason reads the SkippedReason of a plugin Result, failing
// when the result is not skipped.
func skippedReason(t *testing.T, out any) string {
	t.Helper()
	reason, skipped := resultSkip(out)
	if !skipped {
		t.Fatalf("result %T is not skipped: %+v", out, out)
	}
	return reason
}

// resultSkip reads the Skipped / SkippedReason fields of a plugin
// Result; a result without them is not skipped.
func resultSkip(out any) (reason string, skipped bool) {
	value := reflect.ValueOf(out)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return "", false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return "", false
	}
	skippedField := value.FieldByName("Skipped")
	reasonField := value.FieldByName("SkippedReason")
	if !skippedField.IsValid() || !reasonField.IsValid() || !skippedField.Bool() {
		return "", false
	}
	return reasonField.String(), true
}

// hasSkipFields reports whether a plugin Result has the Skipped /
// SkippedReason fields.
func hasSkipFields(out any) bool {
	value := reflect.ValueOf(out)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return false
		}
		value = value.Elem()
	}
	return value.Kind() == reflect.Struct &&
		value.FieldByName("Skipped").IsValid() && value.FieldByName("SkippedReason").IsValid()
}
