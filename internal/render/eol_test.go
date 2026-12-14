package render

import "testing"

func TestEnsureTrailingNewline(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"":           "",
		"<svg/>":     "<svg/>\n",
		"<svg/>\n":   "<svg/>\n",
		"<svg/>\n\n": "<svg/>\n\n",
		"{\"a\":1}":  "{\"a\":1}\n",
	}
	for input, want := range cases {
		if got := EnsureTrailingNewline(input); got != want {
			t.Errorf("EnsureTrailingNewline(%q) = %q, want %q", input, got, want)
		}
	}
}
