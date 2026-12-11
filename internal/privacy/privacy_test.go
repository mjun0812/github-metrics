package privacy_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"testing"

	"github.com/mjun0812/github-metrics/internal/privacy"
)

func TestParseMode(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]privacy.Mode{
		"":        privacy.Redact,
		"redact":  privacy.Redact,
		"SHOW":    privacy.Show,
		"omit":    privacy.Omit,
		"unknown": privacy.Redact,
	} {
		if got := privacy.ParseMode(value); got != want {
			t.Errorf("ParseMode(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestRepos_Name(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		mode    privacy.Mode
		private bool
		id      string
		want    string
	}{
		{privacy.Redact, false, "42", "alice/payroll"},
		{privacy.Redact, true, "42", "(private 42)"},
		{privacy.Redact, true, "", "(private #1)"},
		{privacy.Omit, true, "42", "(private 42)"},
		{privacy.Show, true, "42", "alice/payroll"},
	} {
		if got := privacy.New(test.mode).Name("alice/payroll", test.id, test.private); got != test.want {
			t.Errorf("%s: Name(private=%v, id=%q) = %q, want %q", test.mode, test.private, test.id, got, test.want)
		}
	}
	var unset *privacy.Repos
	if got := unset.Name("alice/payroll", "42", true); got != "(private 42)" {
		t.Errorf("nil Repos: Name = %q, want the alias", got)
	}
}

func TestRepos_TextReplacesWholeNames(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	repos.Name("alice/pay", "42", true)
	text := "alice/pay failed; https://github.com/Alice/pay.git denied; /repos/alice/pay/commits; alice/payroll, xalice/pay, alice/pay-two ok"
	want := "(private 42) failed; https://github.com/(private 42) denied; /repos/(private 42)/commits; alice/payroll, xalice/pay, alice/pay-two ok"
	if got := repos.Text(text); got != want {
		t.Errorf("Text\n got %q\nwant %q", got, want)
	}
}

// TestRepos_TextBeforeFullStops asserts a recorded name followed by full
// stops, as at the end of a sentence, is replaced and the full stops
// kept, while a longer name is not.
func TestRepos_TextBeforeFullStops(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	repos.Name("alice/pay", "42", true)
	for text, want := range map[string]string{
		"See alice/pay.":          "See (private 42).",
		"See alice/pay...":        "See (private 42)...",
		"Clone alice/pay.git.":    "Clone (private 42).",
		"alice/pay./docs":         "(private 42)./docs",
		"See alice/pay.v2.":       "See alice/pay.v2.",
		"See alice/payroll.":      "See alice/payroll.",
		"See bob/x. Not alice/p.": "See bob/x. Not alice/p.",
	} {
		if got := repos.Text(text); got != want {
			t.Errorf("Text(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestRepos_TextUnderShow(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Show)
	repos.Name("alice/pay", "42", true)
	if got := repos.Text("alice/pay"); got != "alice/pay" {
		t.Errorf("Text = %q, want the name", got)
	}
}

func TestRepos_Error(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	repos.Name("alice/pay", "42", true)
	err := repos.Error(fmt.Errorf("clone alice/pay: %w", fs.ErrPermission))
	if got := err.Error(); got != "clone (private 42): permission denied" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Error("errors.Is lost the wrapped error")
	}
	if repos.Error(nil) != nil {
		t.Error("Error(nil) != nil")
	}
}

func TestRepos_Logger(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	var out bytes.Buffer
	logger := repos.Logger(slog.New(slog.NewTextHandler(&out, nil))).With("repo", "alice/pay")
	repos.Name("alice/pay", "42", true)
	logger.WithGroup("fetch").Warn("alice/pay failed",
		"err", errors.New("GET /repos/alice/pay: 404"),
		slog.Group("detail", "name", "alice/pay"))
	if got := out.String(); bytes.Contains(out.Bytes(), []byte("alice/pay")) {
		t.Errorf("log names the repository: %s", got)
	}
}

func TestRepos_NamesAndCloneURL(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	alias := repos.Name("Alice/Pay", "42", true)
	if got := repos.Names(alias); !slices.Equal(got, []string{"alice/pay"}) {
		t.Errorf("Names = %q", got)
	}
	repos.SetCloneURL(alias, "https://github.com/alice/pay.git")
	if got := repos.CloneURL(alias); got != "https://github.com/alice/pay.git" {
		t.Errorf("CloneURL = %q", got)
	}
	noID := repos.Name("alice/other", "", true)
	repos.SetCloneURL(noID, "https://github.com/alice/other.git")
	if got := repos.CloneURL(noID); got != "https://github.com/alice/other.git" {
		t.Errorf("CloneURL of a numbered alias = %q", got)
	}
	repos.SetCloneURL(privacy.Alias(""), "https://github.com/alice/shared.git")
	if got := repos.CloneURL(privacy.Alias("")); got != "" {
		t.Errorf("CloneURL of (private) = %q, want none", got)
	}
}

// TestRepos_NameNumbersRepositoriesWithoutID asserts each private
// repository GitHub gave no ID for has an alias of its own, kept for
// the run even when its ID comes later, and still found by its name.
func TestRepos_NameNumbersRepositoriesWithoutID(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	first := repos.Name("alice/one", "", true)
	second := repos.Name("bob/two", "", true)
	if first != "(private #1)" || second != "(private #2)" {
		t.Errorf("aliases = %q, %q; want (private #1), (private #2)", first, second)
	}
	if again := repos.Name("Alice/One", "", true); again != first {
		t.Errorf("alice/one again = %q, want %q", again, first)
	}
	if withID := repos.Name("alice/one", "42", true); withID != first {
		t.Errorf("alice/one with an ID later = %q, want %q kept", withID, first)
	}
	if got := repos.Names(first); !slices.Equal(got, []string{"alice/one"}) {
		t.Errorf("Names(%q) = %q, want [alice/one]", first, got)
	}
	if got := repos.Text("alice/one and bob/two"); got != "(private #1) and (private #2)" {
		t.Errorf("Text = %q", got)
	}
	withIDFirst := repos.Name("carol/three", "7", true)
	if again := repos.Name("carol/three", "", true); withIDFirst != "(private 7)" || again != withIDFirst {
		t.Errorf("carol/three = %q then %q, want (private 7) both times", withIDFirst, again)
	}
	var unset *privacy.Repos
	if got := unset.Name("alice/one", "", true); got != "(private)" {
		t.Errorf("nil Repos: Name = %q, want (private)", got)
	}
}

// TestRepos_JSONAfterEscapes asserts JSON replaces a recorded name right
// after an escaped character, which Text cannot tell from the name, and
// keeps the escapes and longer names as they are: the decoded result is
// what Text makes of the value itself.
func TestRepos_JSONAfterEscapes(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Redact)
	repos.Name("alice/payroll", "42", true)
	for value, want := range map[string]string{
		"see\nalice/payroll":      "see\n(private 42)",
		"\talice/payroll":         "\t(private 42)",
		"<alice/payroll>":         "<(private 42)>",
		"a&alice/payroll.":        "a&(private 42).",
		`back\alice/payroll`:      `back\(private 42)`,
		`quote "alice/payroll"`:   `quote "(private 42)"`,
		"x alice/payroll":         "x (private 42)",
		"\nalice/payroll-two":     "\nalice/payroll-two",
		"éalice/payroll":          "é(private 42)",
		`\nalice/payroll as text`: `\nalice/payroll as text`,
	} {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := json.Unmarshal([]byte(repos.JSON(string(body))), &got); err != nil {
			t.Fatalf("JSON(%s) is not valid JSON: %v", body, err)
		}
		if got != want {
			t.Errorf("JSON(%s) decodes to %q, want %q", body, got, want)
		}
		if text := repos.Text(value); got != text {
			t.Errorf("JSON(%s) decodes to %q, but Text of the value is %q", body, got, text)
		}
	}
}
