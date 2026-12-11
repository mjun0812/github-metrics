package languages

import (
	"testing"
	"time"
)

func TestParseThreshold(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want float64
	}{
		{"", 0},
		{"5%", 0.05},
		{"  5%  ", 0.05},
		{"0.05", 0.05},
		{"abc", 0},
		{"%", 0}, // percent sign with empty numeric → ParseFloat fails → 0
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := parseThreshold(tc.in); got != tc.want {
				t.Errorf("parseThreshold(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSplitPair(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, sep             string
		wantLeft, wantRight string
		wantOK              bool
	}{
		{"a:b", ":", "a", "b", true},
		{"a : b", ":", "a", "b", true},
		{"a::b", ":", "a", ":b", true},
		{":b", ":", "", "", false},
		{"a:", ":", "", "", false},
		{"no-sep", ":", "", "", false},
		{"k -> v", " -> ", "k", "v", true}, // multi-char separator
	}
	for _, tc := range cases {
		t.Run(tc.in+"|"+tc.sep, func(t *testing.T) {
			t.Parallel()
			l, r, ok := splitPair(tc.in, tc.sep)
			if l != tc.wantLeft || r != tc.wantRight || ok != tc.wantOK {
				t.Errorf("splitPair(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.in, tc.sep, l, r, ok, tc.wantLeft, tc.wantRight, tc.wantOK)
			}
		})
	}
}

// The analysis timeouts are minutes, or a duration with a unit; a value
// that is not a number keeps the default. Limits are applied by the
// action before the plugin runs (internal/action/bounds.go).
func TestParseIndepthInputs_Timeouts(t *testing.T) {
	t.Parallel()
	const (
		defTotal = 15 * time.Minute
		defRepo  = 7*time.Minute + 30*time.Second
	)
	for _, tc := range []struct {
		name            string
		total, repo     any
		wantTotal, want time.Duration
	}{
		{"unset", nil, nil, defTotal, defRepo},
		{"action strings", "60", "10", 60 * time.Minute, 10 * time.Minute},
		{"numbers", 30, 2.5, 30 * time.Minute, 2*time.Minute + 30*time.Second},
		{"unit strings", "1h", "90s", time.Hour, 90 * time.Second},
		{"zero", "0", "0", 0, 0},
		{"not a number", "soon", "NaN", defTotal, defRepo},
		{"empty", "", "", defTotal, defRepo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := map[string]any{}
			if tc.total != nil {
				in["plugin_languages_analysis_timeout"] = tc.total
			}
			if tc.repo != nil {
				in["plugin_languages_analysis_timeout_repositories"] = tc.repo
			}
			got := parseIndepthInputs(in)
			if got.timeoutTotal != tc.wantTotal || got.timeoutRepo != tc.want {
				t.Errorf("total/repository = %v/%v, want %v/%v", got.timeoutTotal, got.timeoutRepo, tc.wantTotal, tc.want)
			}
		})
	}
}
