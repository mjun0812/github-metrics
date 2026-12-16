package action

import (
	"fmt"
	"strings"
)

// ConfigError flags a user-supplied input value that fails validation
// at startup. It is intentionally separate from xerrors.RetryableError
// (this error class is never retried).
// Callers should print the message verbatim + exit 1.
type ConfigError struct {
	Key   string
	Value string
	Msg   string
}

func (e *ConfigError) Error() string { return e.Msg }

// OutputActionRegistry holds the supported output_action values. The
// registry is returned by DefaultRegistry(); callers do not need to
// allocate their own.
type OutputActionRegistry struct {
	Supported     []string
	supportedList string // pre-computed " / "-joined for Validate's error message
}

// DefaultRegistry returns the canonical registry: none, commit,
// pull-request, pull-request-merge, pull-request-squash and
// pull-request-rebase.
func DefaultRegistry() *OutputActionRegistry {
	supported := []string{
		"none",
		"commit",
		"pull-request",
		"pull-request-merge",
		"pull-request-squash",
		"pull-request-rebase",
	}
	return &OutputActionRegistry{
		Supported:     supported,
		supportedList: strings.Join(supported, " / "),
	}
}

// Validate returns nil iff value is one of the Supported entries.
// Otherwise it returns a *ConfigError suitable for fail-fast exit 1.
func (r *OutputActionRegistry) Validate(value string) error {
	for _, s := range r.Supported {
		if value == s {
			return nil
		}
	}
	return &ConfigError{
		Key:   "output_action",
		Value: value,
		Msg: fmt.Sprintf(
			"output_action=%q is not a recognized value. Supported: %s. "+
				"See https://github.com/mjun0812/github-metrics/blob/main/action.yml for the full input contract.",
			value, r.supportedList,
		),
	}
}
