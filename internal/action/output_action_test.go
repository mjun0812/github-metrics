package action

import (
	"errors"
	"strings"
	"testing"
)

func TestRegistry_Validate_UnsupportedYieldsConfigError(t *testing.T) {
	t.Parallel()
	registry := DefaultRegistry()
	for _, value := range []string{"gist", "markdown commit"} {
		t.Run(value, func(t *testing.T) {
			var ce *ConfigError
			if err := registry.Validate(value); !errors.As(err, &ce) {
				t.Fatalf("Validate(%q) = %v, want *ConfigError", value, err)
			}
			if ce.Key != "output_action" || ce.Value != value {
				t.Errorf("ConfigError(key=%q, value=%q), want output_action / %q", ce.Key, ce.Value, value)
			}
		})
	}
}

func TestRegistry_Validate_UnknownValueShowsSupported(t *testing.T) {
	t.Parallel()
	r := DefaultRegistry()
	err := r.Validate("foo-bar-baz")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "Supported:") {
		t.Errorf("unknown-value message should list Supported values; got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "commit") {
		t.Errorf("Supported list should include 'commit'; got %q", err.Error())
	}
}
