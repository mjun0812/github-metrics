package effort

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
)

// sampleResult is a result of three repositories under two owners.
func sampleResult(t *testing.T) *Result {
	t.Helper()
	cfg, err := readSettings(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	result := &Result{Models: cfg.models, Currency: "$", Costs: true}
	owners := map[string]*GroupEstimate{}
	for _, repo := range []struct {
		name string
		code int64
	}{{"acme/engine", 52000}, {"acme/web_ui", 8100}, {"octocat/hello-world", 120}} {
		lines := sourcecode.Lines{Files: 3, Code: repo.code, Comment: repo.code / 10}
		estimates := cfg.estimate(repo.code)
		result.Repositories = append(result.Repositories, RepositoryEstimate{
			Name: repo.name, Lines: lines, Estimates: estimates,
			Languages: map[string]sourcecode.Lines{"Go": lines},
		})
		owner, _, _ := strings.Cut(repo.name, "/")
		if owners[owner] == nil {
			owners[owner] = &GroupEstimate{Name: owner}
			defer func() { result.Owners = append(result.Owners, *owners[owner]) }()
		}
		owners[owner].add(lines, estimates)
		result.Total.add(lines, estimates)
	}
	return result
}

func partialContext(result *Result, inputs map[string]any) *templates.PartialContext {
	data := plugins.NewData()
	if result != nil {
		data.SetPlugin(Name, result)
	}
	return &templates.PartialContext{Data: data, Inputs: inputs}
}

// assertWellFormed asserts markup parses as XML.
func assertWellFormed(t *testing.T, markup string) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(markup))
	for {
		_, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("markup is not well-formed: %v\n%s", err, markup)
		}
	}
}

// TestPartial asserts the section's tables and that its height is the
// sum of its rows.
func TestPartial(t *testing.T) {
	t.Parallel()
	got, height, err := Partial(context.Background(), partialContext(sampleResult(t), map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	assertWellFormed(t, got)
	for _, want := range []string{
		"Development effort", ">3 repositories<", ">60.2k lines of code<", ">2 owners<",
		">COCOMO II<", ">SEER-SEM<", ">Cost<", ">acme<", ">acme/engine<", ">octocat/hello-world<",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q", want)
		}
	}
	// Header, one chip row, the totals table (labels and three
	// models), the owners table (labels and two owners) and the
	// repositories table (labels and three repositories), with a gap
	// before each table.
	want := chrome.SectionHeaderPitch + 26 + 3*gapPitch + 3*labelPitch + 8*chrome.FieldPitch
	if height != int(want) {
		t.Errorf("height = %d, want %v", height, want)
	}
}

// TestPartialLimits asserts plugin_effort_display_limit and
// plugin_effort_sections trim the tables, and a result without costs
// has no cost column.
func TestPartialLimits(t *testing.T) {
	t.Parallel()
	result := sampleResult(t)
	result.Costs = false
	got, _, err := Partial(context.Background(), partialContext(result, map[string]any{
		"plugin_effort_display_limit": 1,
		"plugin_effort_sections":      "totals, repositories",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, ">acme/engine<") || strings.Contains(got, "acme/web") {
		t.Error("want the first repository alone")
	}
	if strings.Contains(got, ">Owner<") || strings.Contains(got, ">Cost<") {
		t.Error("want neither the owners table nor the cost column")
	}
}

// TestPartialOmitted asserts a missing or skipped result renders
// nothing.
func TestPartialOmitted(t *testing.T) {
	t.Parallel()
	for _, result := range []*Result{nil, {Skipped: true}} {
		got, height, err := Partial(context.Background(), partialContext(result, nil))
		if err != nil || got != "" || height != 0 {
			t.Errorf("result %+v: got %q, %d, %v, want nothing", result, got, height, err)
		}
	}
}

// TestPartialNothingCounted asserts a result without a counted
// repository says so.
func TestPartialNothingCounted(t *testing.T) {
	t.Parallel()
	got, _, err := Partial(context.Background(), partialContext(&Result{Models: []string{ModelCOCOMO}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	assertWellFormed(t, got)
	if !strings.Contains(got, "No repository could be counted") {
		t.Errorf("section lacks the empty notice:\n%s", got)
	}
}

// TestMarkdown asserts the markdown tables and links.
func TestMarkdown(t *testing.T) {
	t.Parallel()
	got, err := Markdown(context.Background(), partialContext(sampleResult(t), map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"### Development effort",
		"| Model | Effort | Schedule | Team | Cost |",
		"| COCOMO II | ",
		`<a href="https://github.com/acme">acme</a>`,
		`<a href="https://github.com/acme/web_ui">acme/web&#95;ui</a>`,
		"| Repository | Code lines | COCOMO II | SEER-SEM |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("markdown lacks %q:\n%s", want, got)
		}
	}
	// The section passes the Markdown lint as the output format emits it.
	mdlint.Check(t, mdlint.Output, map[string]string{"output.md": markdown.Assemble([]markdown.Section{{Slug: Name, Body: got}}, "")})
}

// TestFormat asserts the quantity formats.
func TestFormat(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ got, want string }{
		{FormatEffort(4.25), "4.2 pm"},
		{FormatEffort(37.4), "37 pm"},
		{FormatEffort(1234), "1.2k pm"},
		{FormatSchedule(11.57), "12 months"},
		{FormatStaff(3.2), "3.2 FTE"},
		{FormatCost("€", 416368), "€416.4k"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

// TestShownOwners asserts the owners past the limit fold into one row
// holding their sum, and that a single leftover owner keeps its own row.
func TestShownOwners(t *testing.T) {
	t.Parallel()
	owners := []GroupEstimate{
		{Name: "a", Repositories: 2, Lines: sourcecode.Lines{Code: 400}, Estimates: Estimates{COCOMO: &Estimate{EffortMonths: 4, ScheduleMonths: 3}}},
		{Name: "b", Repositories: 1, Lines: sourcecode.Lines{Code: 300}, Estimates: Estimates{COCOMO: &Estimate{EffortMonths: 3, ScheduleMonths: 5}}},
		{Name: "c", Repositories: 3, Lines: sourcecode.Lines{Code: 200}, Estimates: Estimates{COCOMO: &Estimate{EffortMonths: 2, ScheduleMonths: 2}}},
	}
	shown := shownOwners(owners, 1)
	if len(shown) != 2 || shown[0].Name != "a" {
		t.Fatalf("shownOwners(1) = %+v, want a and a folded row", shown)
	}
	rest := shown[1]
	if !rest.folded || rest.Name != "2 other owners" || rest.Repositories != 4 || rest.Lines.Code != 500 ||
		rest.COCOMO.EffortMonths != 5 || rest.COCOMO.ScheduleMonths != 5 {
		t.Errorf("folded row = %+v (COCOMO %+v), want b and c summed", rest, rest.COCOMO)
	}
	if owners[1].COCOMO.EffortMonths != 3 {
		t.Error("folding changed an owner it summed")
	}
	if got := shownOwners(owners, 2); len(got) != 3 || got[2].folded {
		t.Errorf("shownOwners(2) = %+v, want all three, none folded", got)
	}
	if got := shownOwners(owners, 0); got != nil {
		t.Errorf("shownOwners(0) = %+v, want none", got)
	}
}

// TestPartialSubsets asserts the chips name the counted subsets when
// not all of them are, and say nothing when they all are.
func TestPartialSubsets(t *testing.T) {
	t.Parallel()
	result := sampleResult(t)
	for _, tc := range []struct {
		subsets []string
		want    string
	}{
		{[]string{SubsetLogic}, "logic code only"},
		{[]string{SubsetMarkup}, "markup only"},
		{[]string{SubsetBuild}, "build scripts only"},
		{[]string{SubsetLogic, SubsetBuild}, "logic code and build scripts only"},
		{subsets, ""},
	} {
		if got := subsetsLabel(tc.subsets); got != tc.want {
			t.Errorf("subsetsLabel(%v) = %q, want %q", tc.subsets, got, tc.want)
		}
	}
	result.Subsets = []string{SubsetLogic}
	markup, _, err := Partial(context.Background(), partialContext(result, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(markup, ">logic code only<") {
		t.Error("partial: want a logic code only chip")
	}
}

// TestSubsetOf asserts build languages, including those linguist files
// as data, are build scripts, other programming languages logic,
// linguist markup markup, and data and prose no subset.
func TestSubsetOf(t *testing.T) {
	t.Parallel()
	for lang, want := range map[string]string{
		"Go": SubsetLogic, "Shell": SubsetLogic, "HTML": SubsetMarkup, "CSS": SubsetMarkup,
		"Makefile": SubsetBuild, "Maven POM": SubsetBuild, "Gradle": SubsetBuild, "Dockerfile": SubsetBuild,
		"JSON": "", "YAML": "", "Markdown": "",
	} {
		if got := subsetOf(lang); got != want {
			t.Errorf("subsetOf(%q) = %q, want %q", lang, got, want)
		}
	}
}

// TestPartialSections asserts plugin_effort_sections picks the tables of
// the card and the markdown.
func TestPartialSections(t *testing.T) {
	t.Parallel()
	inputs := map[string]any{"plugin_effort_sections": "owners"}
	got, _, err := Partial(context.Background(), partialContext(sampleResult(t), inputs))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, ">Owner<") || strings.Contains(got, ">Model<") || strings.Contains(got, ">Repository<") {
		t.Errorf("partial: want the owners table alone:\n%s", got)
	}
	md, err := Markdown(context.Background(), partialContext(sampleResult(t), inputs))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "| Owner |") || strings.Contains(md, "| Model |") || strings.Contains(md, "| Repository |") {
		t.Errorf("markdown: want the owners table alone:\n%s", md)
	}
	if _, err := readSettings(map[string]any{"plugin_effort_sections": "totals, everything"}); err == nil {
		t.Error("an unknown section: want an error")
	}
}

// TestPartialThreeModels asserts all three models get a column in the
// breakdown tables, each within the card, and the basic model reads
// from plugin_effort_basic_project_type.
func TestPartialThreeModels(t *testing.T) {
	t.Parallel()
	cfg, err := readSettings(map[string]any{"plugin_effort_models": "cocomo, seer, basic", "plugin_effort_basic_project_type": "Embedded"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.basic != basicCOCOMOModes["embedded"] {
		t.Errorf("basic = %+v, want the embedded constants", cfg.basic)
	}
	estimates := cfg.estimate(10000)
	if estimates.Basic == nil || estimates.COCOMO == nil || estimates.SEER == nil {
		t.Fatalf("estimates = %+v, want all three models", estimates)
	}
	result := &Result{Models: cfg.models, Currency: "$", Costs: true, Owners: []GroupEstimate{}}
	lines := sourcecode.Lines{Files: 1, Code: 10000}
	result.Repositories = []RepositoryEstimate{{Name: "acme/app", Lines: lines, Estimates: estimates}}
	result.Total.add(lines, estimates)
	got, _, err := Partial(context.Background(), partialContext(result, nil))
	if err != nil {
		t.Fatal(err)
	}
	assertWellFormed(t, got)
	for _, want := range []string{">COCOMO II<", ">SEER-SEM<", ">COCOMO 81<", ">" + FormatEffort(estimates.Basic.EffortMonths) + "<"} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q", want)
		}
	}
	for _, col := range layoutFor(3).models {
		if col.center+col.width/2 > chrome.CardWidth-inset {
			t.Errorf("column %+v runs past the card", col)
		}
	}
	if _, err := readSettings(map[string]any{"plugin_effort_basic_project_type": "huge"}); err == nil {
		t.Error("an unknown project type: want an error")
	}
}

// TestPartialCountedNotice asserts the card and the markdown say how
// many repositories were only partly counted, hidden ones included, and
// say nothing when every count finished.
func TestPartialCountedNotice(t *testing.T) {
	t.Parallel()
	result := sampleResult(t)
	if chips := strings.Join(summaryChips(result), "|"); strings.Contains(chips, "partly counted") {
		t.Errorf("chips = %q, want no notice for complete counts", chips)
	}
	result.Partial = []string{"acme/engine"}
	result.PartialHidden = 1
	got, _, err := Partial(context.Background(), partialContext(result, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, ">2 repositories partly counted<") {
		t.Error("partial: want a 2 repositories partly counted chip")
	}
	md, err := Markdown(context.Background(), partialContext(result, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "2 repositories partly counted") {
		t.Errorf("markdown lacks the notice:\n%s", md)
	}
}
