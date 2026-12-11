package privacy_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/privacy"
)

// randomAlias matches a random alias, "(private #<random>)", as a whole.
var randomAlias = regexp.MustCompile(`^\(private #[1-9][0-9]{8}\)$`)

// randomAliasForm stands, as a want, for any random alias.
const randomAliasForm = "(private #<random>)"

func TestParseMode(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]privacy.Mode{
		"":           privacy.GitHubID,
		"github_id":  privacy.GitHubID,
		"GITHUB_ID":  privacy.GitHubID,
		"RANDOM":     privacy.Random,
		"SLUG":       privacy.Slug,
		"show":       privacy.GitHubID,
		"redact":     privacy.GitHubID,
		"omit":       privacy.GitHubID,
		"internalId": privacy.GitHubID,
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
		{privacy.GitHubID, false, "42", "alice/payroll"},
		{privacy.GitHubID, true, "42", "(private 42)"},
		{privacy.GitHubID, true, "", randomAliasForm},
		{privacy.Random, true, "42", randomAliasForm},
		{privacy.Random, true, "", randomAliasForm},
		{privacy.Slug, true, "42", "alice/payroll"},
	} {
		got := privacy.New(test.mode).Name("alice/payroll", test.id, test.private)
		if test.want == randomAliasForm && !randomAlias.MatchString(got) || test.want != randomAliasForm && got != test.want {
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
	repos := privacy.New(privacy.GitHubID)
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
	repos := privacy.New(privacy.GitHubID)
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
	repos := privacy.New(privacy.Slug)
	repos.Name("alice/pay", "42", true)
	if got := repos.Text("alice/pay"); got != "alice/pay" {
		t.Errorf("Text = %q, want the name", got)
	}
}

func TestRepos_Error(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.GitHubID)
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
	repos := privacy.New(privacy.GitHubID)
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
	repos := privacy.New(privacy.GitHubID)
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
		t.Errorf("CloneURL of a random alias = %q", got)
	}
	repos.SetCloneURL(privacy.Alias(""), "https://github.com/alice/shared.git")
	if got := repos.CloneURL(privacy.Alias("")); got != "" {
		t.Errorf("CloneURL of (private) = %q, want none", got)
	}
}

// TestRepos_NameRandomForRepositoriesWithoutID asserts each private
// repository GitHub gave no ID for has a random alias of its own, as
// Random gives, kept for the run even when its ID comes later, and
// still found by its name.
func TestRepos_NameRandomForRepositoriesWithoutID(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.GitHubID)
	first := repos.Name("alice/one", "", true)
	second := repos.Name("bob/two", "", true)
	if !randomAlias.MatchString(first) || !randomAlias.MatchString(second) || first == second {
		t.Errorf("aliases = %q, %q; want two random aliases", first, second)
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
	if got := repos.Text("alice/one and bob/two"); got != first+" and "+second {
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
	repos := privacy.New(privacy.GitHubID)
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

// TestContainsAlias asserts ContainsAlias finds each form of alias
// anywhere in a text, and nothing else that starts like one.
func TestContainsAlias(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"habits: push (private 9001): boom":    true,
		"commit (private #482139075)/abc":      true,
		"(private #2)":                         true,
		"(private)":                            true,
		"languages.recent: commit octocat/a/b": false,
		"a (private) note (privately held) x":  true,
		"(privately held)":                     false,
		"(private repo)":                       false,
		"(private kq7x2mzt)":                   false,
		"(private #kq7x2mzt)":                  false,
		"(private repository)":                 false,
	} {
		if got := privacy.ContainsAlias(text); got != want {
			t.Errorf("ContainsAlias(%q) = %v, want %v", text, got, want)
		}
	}
}

// TestRepos_Random asserts that under Random each private repository
// gets an alias of the random form, rather than one of its GitHub ID,
// of its own within the run and kept for it, and that the ID in a REST
// path is replaced by it.
func TestRepos_Random(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Random)
	pay := repos.Name("alice/pay", "42", true)
	if !randomAlias.MatchString(pay) || !privacy.ContainsAlias(pay) {
		t.Fatalf("Name = %q, want a random alias", pay)
	}
	if again := repos.Name("Alice/Pay", "42", true); again != pay {
		t.Errorf("Name again = %q, want %q", again, pay)
	}
	if other := repos.Name("alice/tax", "43", true); other == pay {
		t.Errorf("two repositories share alias %q", pay)
	}
	text := "GET https://api.github.com/repositories/42/commits/abc: 404; /repositories/420/x; alice/pay"
	want := "GET https://api.github.com/repositories/" + pay + "/commits/abc: 404; /repositories/420/x; " + pay
	if got := repos.Text(text); got != want {
		t.Errorf("Text\n got %q\nwant %q", got, want)
	}
	idRepos := privacy.New(privacy.GitHubID)
	idRepos.Name("alice/pay", "42", true)
	if got := idRepos.Text("/repositories/42/commits"); got != "/repositories/42/commits" {
		t.Errorf("GitHubID: Text = %q, want the path unchanged", got)
	}
}

// TestRepos_IsPrivateAndMentionsPrivate asserts private repositories
// are told apart in every mode: by alias, and under Slug by the names
// Name recorded.
func TestRepos_IsPrivateAndMentionsPrivate(t *testing.T) {
	t.Parallel()
	for _, mode := range []privacy.Mode{privacy.Slug, privacy.GitHubID, privacy.Random} {
		repos := privacy.New(mode)
		shown := repos.Name("alice/pay", "42", true)
		repos.Name("alice/site", "7", false)
		if !repos.IsPrivate(shown) || repos.IsPrivate("alice/site") {
			t.Errorf("%s: IsPrivate(%q) false or IsPrivate(alice/site) true", mode, shown)
		}
		if !repos.MentionsPrivate("habits: push " + shown + ": boom") {
			t.Errorf("%s: MentionsPrivate misses %q", mode, shown)
		}
		if repos.MentionsPrivate("habits: push alice/site: boom") || repos.MentionsPrivate("alice/payroll failed") {
			t.Errorf("%s: MentionsPrivate matches a public repository", mode)
		}
	}
	repos := privacy.New(privacy.Slug)
	repos.Name("alice/pay", "42", true)
	if !repos.MentionsPrivate("clone https://github.com/Alice/pay.git failed.") {
		t.Error("Slug: MentionsPrivate misses a clone URL")
	}
}

// TestRepos_RandomStrayID asserts that under Random every complete
// integer that is a recorded GitHub ID outside a REST path is replaced
// by its alias, whatever non-digit is next to it, and reported at info
// level without the ID, while a longer integer is kept, a REST path is
// replaced without a report, and GitHubID replaces nothing.
func TestRepos_RandomStrayID(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	repos := privacy.New(privacy.Random)
	repos.SetLogger(slog.New(slog.NewTextHandler(&out, nil)))
	alias := repos.Name("alice/pay", "9001001", true)

	if got := repos.Text("GET /repositories/9001001/commits failed"); got != "GET /repositories/"+alias+"/commits failed" || out.Len() != 0 {
		t.Errorf("REST path: Text = %q, log %q; want the ID replaced without a report", got, out.String())
	}

	text := "repository 9001001 failed; 90010011, 19001001, a9001001, 9001001b, v_9001001, 9001001.0"
	want := "repository " + alias + " failed; 90010011, 19001001, a" + alias + ", " + alias + "b, v_" + alias + ", " + alias + ".0"
	if got := repos.Text(text); got != want {
		t.Errorf("Text\n got %q\nwant %q", got, want)
	}
	logged := out.String()
	if !strings.Contains(logged, "level=INFO") || !strings.Contains(logged, "software issue") ||
		!strings.Contains(logged, "count=5") || strings.Contains(logged, "9001001") {
		t.Errorf("log = %q, want one info report of 5 without the ID", logged)
	}

	image := `<image href="data:image/png;base64,iVBOR9001001w0Kalice/pay+/repositories/9001001/9001001==" alt="9001001 alice/pay"/>`
	wantImage := `<image href="data:image/png;base64,iVBOR9001001w0Kalice/pay+/repositories/9001001/9001001==" alt="` + alias + " " + alias + `"/>`
	if got := repos.Text(image); got != wantImage {
		t.Errorf("Text\n got %q\nwant %q; want the base64 payload kept", got, wantImage)
	}
	if got := repos.JSON(`{"avatar":"data:image/jpeg;charset=utf-8;base64,9001001AAAA","id":"9001001"}`); got != `{"avatar":"data:image/jpeg;charset=utf-8;base64,9001001AAAA","id":"`+alias+`"}` {
		t.Errorf("JSON = %q, want the base64 payload kept", got)
	}

	longer := repos.Name("alice/tax", "19001001", true)
	if got := repos.Text("ids 19001001 and 9001001"); got != "ids "+longer+" and "+alias {
		t.Errorf("Text = %q, want each ID replaced by its own alias", got)
	}

	number := strings.TrimSuffix(strings.TrimPrefix(alias, "(private #"), ")")
	jsonInput := `{"error":"id\n9001001","quoted":"say \"9001001\" [9001001]","n":9001001,"list":[9001001,1.5],"after":"9001001"}`
	jsonWant := `{"error":"id\n` + alias + `","quoted":"say \"` + alias + `\" [` + alias + `]","n":` + number +
		`,"list":[` + number + `,1.5],"after":"` + alias + `"}`
	jsonGot := repos.JSON(jsonInput)
	if jsonGot != jsonWant {
		t.Errorf("JSON\n got %q\nwant %q; want the alias in strings and the tracking number as a number", jsonGot, jsonWant)
	}
	if !json.Valid([]byte(jsonGot)) {
		t.Errorf("JSON = %q, want valid JSON", jsonGot)
	}

	idRepos := privacy.New(privacy.GitHubID)
	var idOut bytes.Buffer
	idRepos.SetLogger(slog.New(slog.NewTextHandler(&idOut, nil)))
	idRepos.Name("alice/pay", "9001001", true)
	if got := idRepos.Text("repository 9001001"); got != "repository 9001001" || idOut.Len() != 0 {
		t.Errorf("GitHubID: Text = %q, log %q; want it unchanged", got, idOut.String())
	}
}

// TestRepos_ErrorWrapsOnce asserts Error does not wrap an error it
// already wrapped for the same run.
func TestRepos_ErrorWrapsOnce(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.GitHubID)
	once := repos.Error(errors.New("boom"))
	if twice := repos.Error(once); twice != once {
		t.Errorf("Error(Error(err)) = %#v, want %#v", twice, once)
	}
}

// TestRepos_OtherNameForms asserts a recorded private repository written
// as owner%2Fname is replaced without a report, and with its owner and
// name apart in one run of text is replaced with an info report that
// does not name it, while other text, a longer owner or name, and a run
// broken by white space or a quote are kept.
func TestRepos_OtherNameForms(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	repos := privacy.New(privacy.GitHubID)
	repos.SetLogger(slog.New(slog.NewTextHandler(&out, nil)))
	repos.Name("alice/pay", "42", true)

	if got := repos.Text("GET /repos/alice%2Fpay and Alice%2fPay."); got != "GET /repos/(private 42) and (private 42)." || out.Len() != 0 {
		t.Errorf("encoded: Text = %q, log %q; want it replaced without a report", got, out.String())
	}

	text := `see alice:pay, alice\/pay and github.com/alice/tree/x/pay; keep malice:pay, alice:payroll, alice-pay, alice pay, "alice" "pay"`
	want := `see (private 42), (private 42) and github.com/(private 42); keep malice:pay, alice:payroll, alice-pay, alice pay, "alice" "pay"`
	if got := repos.Text(text); got != want {
		t.Errorf("loose: Text\n got %q\nwant %q", got, want)
	}
	logged := out.String()
	if !strings.Contains(logged, "level=INFO") || !strings.Contains(logged, "unexpected form") ||
		!strings.Contains(logged, "count=3") || strings.Contains(logged, "alice") {
		t.Errorf("log = %q, want one info report of 3 that does not name the repository", logged)
	}

	if !repos.MentionsPrivate("push alice%2Fpay failed") || !repos.MentionsPrivate("push alice:pay failed") {
		t.Error("MentionsPrivate misses an encoded or loose form")
	}
	slug := privacy.New(privacy.Slug)
	slug.Name("alice/pay", "42", true)
	if got := slug.Text("alice%2Fpay alice:pay"); got != "alice%2Fpay alice:pay" || !slug.MentionsPrivate("alice:pay") {
		t.Errorf("Slug: Text = %q; want it unchanged and still told apart", got)
	}
}

// TestRepos_OtherNameFormsAdjacentAndJSON asserts forms a single
// character apart are each replaced, and that in a JSON text a form
// right after an escaping backslash is kept, so the JSON stays valid,
// while one after an escaped backslash is replaced.
func TestRepos_OtherNameFormsAdjacentAndJSON(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.GitHubID)
	repos.Name("alice/pay", "42", true)
	if got := repos.Text("alice:pay alice:pay,alice%2Fpay alice%2Fpay"); got != "(private 42) (private 42),(private 42) (private 42)" {
		t.Errorf("adjacent: Text = %q, want each replaced", got)
	}

	nobody := privacy.New(privacy.GitHubID)
	nobody.Name("nobody/pay", "7", true)
	jsonInput := `{"d":"x\nobody:pay","e":"x\\nobody:pay","f":"\"nobody%2Fpay\""}`
	jsonWant := `{"d":"x\nobody:pay","e":"x\\(private 7)","f":"\"(private 7)\""}`
	got := nobody.JSON(jsonInput)
	if got != jsonWant {
		t.Errorf("JSON\n got %q\nwant %q", got, jsonWant)
	}
	if !json.Valid([]byte(got)) {
		t.Errorf("JSON = %q, want valid JSON", got)
	}
}

// TestRepos_ReplaceMessage asserts the safe message is shown in every
// mode but Slug, with no repos too, and the original stays in the chain.
func TestRepos_ReplaceMessage(t *testing.T) {
	t.Parallel()
	original := errors.New("lookup octocat/secret failed")
	var noRepos *privacy.Repos
	for name, repos := range map[string]*privacy.Repos{
		"none": noRepos, "github_id": privacy.New(privacy.GitHubID), "random": privacy.New(privacy.Random),
	} {
		replaced := repos.ReplaceMessage(original, "lookup failed")
		if replaced.Error() != "lookup failed" || !errors.Is(replaced, original) {
			t.Errorf("%s: ReplaceMessage = %q, want the safe message with the original in the chain", name, replaced)
		}
	}
	if got := privacy.New(privacy.Slug).ReplaceMessage(original, "lookup failed"); !errors.Is(got, original) || got.Error() != original.Error() {
		t.Errorf("Slug: ReplaceMessage = %q, want the original", got)
	}
}

// TestRepos_JSONEscapeBoundaries asserts a name after a JSON escape is
// replaced, in each form, unless the escape stands for a name character,
// and that MentionsPrivate sees a clone URL ending a sentence.
func TestRepos_JSONEscapeBoundaries(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.GitHubID)
	repos.Name("alice/pay", "42", true)
	jsonInput := `{"a":"line\nalice:pay","b":"\u003calice:pay","c":"\talice%2Fpay","d":"\\alice:pay","e":"\u0061alice:pay"}`
	jsonWant := `{"a":"line\n(private 42)","b":"\u003c(private 42)","c":"\t(private 42)","d":"\\(private 42)","e":"\u0061alice:pay"}`
	got := repos.JSON(jsonInput)
	if got != jsonWant {
		t.Errorf("JSON\n got %q\nwant %q", got, jsonWant)
	}
	if !json.Valid([]byte(got)) {
		t.Errorf("JSON = %q, want valid JSON", got)
	}
	if !repos.MentionsPrivate("clone https://github.com/alice/pay.git.") {
		t.Error("MentionsPrivate misses a clone URL ending a sentence")
	}
}

// TestRepos_RandomStrayIDKeepsUnicodeEscapes asserts the stray-ID sweep
// does not read the hex digits of a JSON "\uXXXX" escape as part of a
// number, so the JSON stays valid, while a number after it is replaced.
func TestRepos_RandomStrayIDKeepsUnicodeEscapes(t *testing.T) {
	t.Parallel()
	repos := privacy.New(privacy.Random)
	alias := repos.Name("alice/pay", "2028123", true)
	got := repos.JSON(`{"a":"x\u2028123","b":"\u2028 2028123"}`)
	want := `{"a":"x\u2028123","b":"\u2028 ` + alias + `"}`
	if got != want {
		t.Errorf("JSON\n got %q\nwant %q", got, want)
	}
	if !json.Valid([]byte(got)) {
		t.Errorf("JSON = %q, want valid JSON", got)
	}
}
