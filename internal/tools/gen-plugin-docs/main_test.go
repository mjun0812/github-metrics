package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

// TestRenderPluginPage_CoreOmitsSampleImage — `core` has no standalone
// visual output, so its rendered page MUST NOT reference a non-existent
// plugin-core.svg image and SHOULD include the canonical no-output notice.
func TestRenderPluginPage_CoreOmitsSampleImage(t *testing.T) {
	t.Parallel()
	meta := metadata.Plugin{Name: "core", Description: "Global configuration and options"}
	got := renderPluginPage("core", meta, nil, nil)
	if strings.Contains(got, "plugin-core.svg") {
		t.Errorf("core page must not reference plugin-core.svg sample image:\n%s", got)
	}
	if !strings.Contains(got, "This plugin emits no standalone SVG") {
		t.Errorf("core page should carry the no-standalone-SVG notice:\n%s", got)
	}
}

// TestRenderPluginPage_HasRequiredSections enforces that the rendered
// plugin page contains the 3 AUTOGEN sections, the sample image and the
// usage snippet.
func TestRenderPluginPage_HasRequiredSections(t *testing.T) {
	t.Parallel()
	meta := metadata.Plugin{
		Name:        "languages",
		Description: "Display language usage across repositories.",
		Inputs: map[string]metadata.Input{
			"plugin_languages": {Description: "Enable languages plugin", Type: "boolean", Default: "no"},
		},
	}
	got := renderPluginPage("languages", meta, []string{"plugin_languages"}, nil)
	for _, want := range []string{
		"<!-- AUTOGEN_START: title-and-description -->",
		"<!-- AUTOGEN_END: title-and-description -->",
		"<!-- AUTOGEN_START: config-table -->",
		"<!-- AUTOGEN_END: config-table -->",
		"<!-- AUTOGEN_START: usage-snippet -->",
		"<!-- AUTOGEN_END: usage-snippet -->",
		"![languages sample](../examples/plugin-languages.svg)",
		"plugin_languages: yes",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered page missing %q in:\n%s", want, got)
		}
	}
}

// TestRenderPluginPageLocale_PreservesHumanZones verifies the
// re-generation path: existing prose under the locale's section headings
// is pulled forward into the new render. Covers all three human-authored
// zones (When to use, Requirements, Notes) in English and Japanese, and
// the case where a previous page has Requirements but no Notes.
func TestRenderPluginPageLocale_PreservesHumanZones(t *testing.T) {
	t.Parallel()
	// page lays out a previously generated page: the title block, the
	// optional "when to use" prose, the generated config / usage blocks,
	// then the trailing human zones.
	page := func(title, when, tail string) string {
		return "<!-- AUTOGEN_START: title-and-description -->\n# " + title + "\n\nold description\n" +
			"<!-- AUTOGEN_END: title-and-description -->\n\n" + when +
			"<!-- AUTOGEN_START: config-table -->\nold config\n<!-- AUTOGEN_END: config-table -->\n\n" +
			"<!-- AUTOGEN_START: usage-snippet -->\nold usage\n<!-- AUTOGEN_END: usage-snippet -->\n\n" + tail
	}

	cases := []struct {
		name     string
		strs     localeStrings
		existing string
		want     []string
		notWant  []string
	}{
		{
			name: "en all zones",
			strs: enStrings,
			existing: page("Plugin: languages",
				"## When to use\n\nHand-authored prose for the when-to-use section.\nSpanning multiple lines.\n\n",
				"## Requirements\n\n**Public repositories with detectable source code.** Hand-authored Requirements paragraph.\n\n"+
					"## Notes\n\nHand-authored notes preserved across regeneration.\n\n"+
					"## References\n\n- ...\n"),
			want: []string{
				"Hand-authored prose for the when-to-use section.",
				"Public repositories with detectable source code",
				"Hand-authored notes preserved across regeneration.",
			},
		},
		{
			name: "en requirements without notes",
			strs: enStrings,
			existing: page("Plugin: languages", "",
				"## Requirements\n\nHand-authored Requirements without a Notes section.\n\n"+
					"## References\n\n- ...\n"),
			want:    []string{"Hand-authored Requirements without a Notes section."},
			notWant: []string{"## Notes"},
		},
		{
			name: "ja all zones",
			strs: jaStrings,
			existing: page("プラグイン: languages",
				"## 利用シーン\n\n手書きの利用シーン説明を保存します。\n\n",
				"## 前提条件\n\n手書きの前提条件。\n\n"+
					"## 備考\n\n手書きの備考。\n\n"+
					"## 参考\n\n- ...\n"),
			want: []string{
				"手書きの利用シーン説明を保存します。",
				"手書きの前提条件。",
				"手書きの備考。",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			meta := metadata.Plugin{Name: "languages", Description: "desc"}
			got := renderPluginPageLocale("languages", meta, nil, []byte(tc.existing), tc.strs)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("human zone lost (%q):\n%s", want, got)
				}
			}
			for _, bad := range tc.notWant {
				if strings.Contains(got, bad) {
					t.Errorf("unexpected %q in:\n%s", bad, got)
				}
			}
		})
	}
}

// TestRenderPluginPage_SkipsEmptySections verifies that first-gen
// pages (no existing human prose) omit the "When to use" and "Notes"
// section headers entirely instead of leaving them empty or filled
// with a TODO placeholder.
func TestRenderPluginPage_SkipsEmptySections(t *testing.T) {
	t.Parallel()
	meta := metadata.Plugin{Name: "habits", Description: "habits desc"}
	got := renderPluginPage("habits", meta, nil, nil)
	if strings.Contains(got, "<!-- TODO:") {
		t.Errorf("TODO placeholder should not be emitted:\n%s", got)
	}
	if strings.Contains(got, "## When to use") {
		t.Errorf("empty When-to-use section should be omitted:\n%s", got)
	}
	if strings.Contains(got, "## Notes") {
		t.Errorf("empty Notes section should be omitted:\n%s", got)
	}
}

// TestRenderGallery_ListsEveryPlugin asserts every adopted plugin has a
// card in the gallery sections, in both languages. A new plugin fails
// here until it is placed in gallerySections.
func TestRenderGallery_ListsEveryPlugin(t *testing.T) {
	t.Parallel()
	for _, strs := range []localeStrings{enStrings, jaStrings} {
		_, sections, found := strings.Cut(mustRenderGallery(t, strs), "### ")
		if !found {
			t.Fatalf("%s: gallery has no section", strs.Code)
		}
		for _, slug := range adoptedSlugs {
			card := fmt.Sprintf("[![%s](docs/examples/", slug)
			link := fmt.Sprintf(".svg)](docs/plugins/%s%s.md)", slug, strs.FileSuffix)
			if !strings.Contains(sections, card) || !strings.Contains(sections, link) {
				t.Errorf("%s: gallery has no card for %q", strs.Code, slug)
			}
		}
	}
}

func mustRenderGallery(t *testing.T, strs localeStrings) string {
	t.Helper()
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	gallery, err := renderGallery(root, strs)
	if err != nil {
		t.Fatal(err)
	}
	return gallery
}

func TestGalleryRows(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		columns    [2][]int
		rowHeights []int
		cells      [2][]galleryCell
	}{
		"cards side by side": {
			columns:    [2][]int{{100}, {80}},
			rowHeights: []int{100},
			cells:      [2][]galleryCell{{{0, 1}}, {{0, 1}}},
		},
		"staggered cards": {
			columns:    [2][]int{{100, 200, 50}, {150, 180}},
			rowHeights: []int{100, 50, 150, 50},
			cells:      [2][]galleryCell{{{0, 1}, {1, 2}, {3, 1}}, {{0, 2}, {2, 2}}},
		},
		"cards that end together": {
			columns:    [2][]int{{100, 100}, {60, 40, 90}},
			rowHeights: []int{60, 40, 100},
			cells:      [2][]galleryCell{{{0, 2}, {2, 1}}, {{0, 1}, {1, 1}, {2, 1}}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rowHeights, cells := galleryRows(tc.columns)
			if !reflect.DeepEqual(rowHeights, tc.rowHeights) || !reflect.DeepEqual(cells, tc.cells) {
				t.Errorf("galleryRows(%v) = %v, %v; want %v, %v", tc.columns, rowHeights, cells, tc.rowHeights, tc.cells)
			}
		})
	}
}

// TestMergeReadme_Idempotent — the first merge injects the gallery block
// at the documented anchor and a second invocation produces zero diff.
func TestMergeReadme_Idempotent(t *testing.T) {
	t.Parallel()
	readme := `# github-metrics

Intro.

---

## Highlights

stuff

## Plugins

table

## Output formats
`
	once, err := mergeReadme(readme, mustRenderGallery(t, enStrings))
	if err != nil {
		t.Fatalf("first merge: %v", err)
	}
	if !strings.Contains(once, galleryMarkerStart) || !strings.Contains(once, galleryMarkerEnd) {
		t.Errorf("gallery markers missing after merge:\n%s", once)
	}
	twice, err := mergeReadme(once, mustRenderGallery(t, enStrings))
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}
	if once != twice {
		t.Errorf("second merge produced diff (re-runs must be idempotent)")
	}
}

func TestApplyTranslation_MergesDescriptionAndInputs(t *testing.T) {
	t.Parallel()
	base := metadata.Plugin{
		Description: "English description",
		Inputs: map[string]metadata.Input{
			"a": {Description: "English A", Type: "boolean", Default: "no"},
			"b": {Description: "English B", Type: "number", Default: "5"},
		},
	}
	overlay := metadata.Plugin{
		Description: "日本語の説明",
		Inputs: map[string]metadata.Input{
			"a": {Description: "日本語 A"},
			"b": {Description: "日本語 B"},
		},
	}
	got, err := applyTranslation(base, overlay)
	if err != nil {
		t.Fatalf("applyTranslation: %v", err)
	}
	if got.Description != "日本語の説明" {
		t.Errorf("description not overridden: %q", got.Description)
	}
	if got.Inputs["a"].Description != "日本語 A" {
		t.Errorf("input a description not overridden: %q", got.Inputs["a"].Description)
	}
	// Machine field must survive the overlay.
	if got.Inputs["a"].Type != "boolean" {
		t.Errorf("input a type dropped: %q", got.Inputs["a"].Type)
	}

	if got.Inputs["b"].Description != "日本語 B" {
		t.Errorf("input b description clobbered: %q", got.Inputs["b"].Description)
	}
}

func TestApplyTranslation_RequiresLocalizedNotes(t *testing.T) {
	t.Parallel()
	overlay := metadata.Plugin{Description: "説明", Inputs: map[string]metadata.Input{"example": {Description: "設定"}}}
	for _, input := range []metadata.Input{{Warning: "new warning"}, {Zero: "new behaviour"}} {
		base := metadata.Plugin{Inputs: map[string]metadata.Input{"example": input}}
		if _, err := applyTranslation(base, overlay); err == nil || !strings.Contains(err.Error(), "example") {
			t.Errorf("expected untranslated note error for example, got %v", err)
		}
	}
}

func TestApplyTranslation_UnknownInputIsError(t *testing.T) {
	t.Parallel()
	base := metadata.Plugin{
		Description: "English",
		Inputs: map[string]metadata.Input{
			"plugin_languages": {Description: "Enable", Type: "boolean"},
		},
	}
	overlay := metadata.Plugin{
		Inputs: map[string]metadata.Input{
			// An input the base does not declare, as a typo would give.
			"plugin_unknown": {Description: "有効化"},
		},
	}
	_, err := applyTranslation(base, overlay)
	if err == nil {
		t.Fatalf("expected error for unknown overlay input, got nil")
	}
	if !strings.Contains(err.Error(), "plugin_unknown") {
		t.Errorf("error should name the offending key, got: %v", err)
	}
}

// TestRenderPluginPageLocale_JAUsesTranslatedHeadings verifies that
// the JA locale swaps the section headings to their Japanese labels,
// preserves the (locale-invariant) AUTOGEN markers and does not leak
// English headings.
func TestRenderPluginPageLocale_JAUsesTranslatedHeadings(t *testing.T) {
	t.Parallel()
	meta := metadata.Plugin{
		Name:        "languages",
		Description: "日本語の説明",
		Inputs: map[string]metadata.Input{
			"plugin_languages": {Description: "有効化", Type: "boolean", Default: "no"},
		},
	}
	got := renderPluginPageLocale("languages", meta, []string{"plugin_languages"}, nil, jaStrings)
	for _, want := range []string{
		"# プラグイン: languages",
		"## サンプル",
		"## 設定 (inputs)",
		"## 使い方",
		"## 参考",
		"日本語の説明",
		"<!-- AUTOGEN_START: title-and-description -->",
		"<!-- AUTOGEN_END: usage-snippet -->",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("JA page missing %q in:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{
		"# Plugin: ",
		"## Sample",
		"## Configuration (inputs)",
		"## Usage",
		"## References",
	} {
		if strings.Contains(got, forbidden) {
			t.Errorf("JA page contains English heading %q:\n%s", forbidden, got)
		}
	}
}

func TestGeneratePluginPage_JAOverlay(t *testing.T) {
	t.Parallel()
	const baseYAML = "name: test\ndescription: |\n  English description.\ninputs:\n  plugin_x:\n    description: |\n      Enable\n    type: boolean\n    default: no\n"

	cases := []struct {
		name     string
		overlay  *string // nil = no metadata_ja.yml
		wantErr  []string
		wantPage bool
		wantBody []string
	}{
		{name: "missing file", wantErr: []string{"metadata_ja.yml"}},
		{name: "empty file", overlay: ptr("# TODO\n"), wantErr: []string{"metadata_ja.yml"}},
		{name: "missing intro", overlay: ptr("description: ' '"), wantErr: []string{"metadata_ja.yml", "plugin description"}},
		{name: "missing input", overlay: ptr("description: 説明"), wantErr: []string{"metadata_ja.yml", "plugin_x"}},
		{name: "empty input", overlay: ptr("description: 説明\ninputs:\n  plugin_x:\n    description: ' '"), wantErr: []string{"metadata_ja.yml", "plugin_x"}},
		{
			name:    "unknown top-level key errors",
			overlay: ptr("summary: |\n  日本語の説明。\n"),
			// The error must name the offending key and the source file.
			wantErr: []string{"summary", "metadata_ja.yml"},
		},
		{
			name:    "malformed YAML errors",
			overlay: ptr("description: { unterminated\n"),
			wantErr: []string{"metadata_ja.yml"},
		},
		{
			name:     "translated overlay emits page",
			overlay:  ptr("description: |\n  日本語の説明。\ninputs:\n  plugin_x:\n    description: |\n      有効化\n"),
			wantPage: true,
			wantBody: []string{"日本語の説明", "有効化", "## サンプル"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			assetsDir := filepath.Join(root, "assets", "plugins", "x")
			if err := os.MkdirAll(assetsDir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(assetsDir, "metadata.yml"), []byte(baseYAML), 0o600); err != nil {
				t.Fatalf("write metadata.yml: %v", err)
			}
			if tc.overlay != nil {
				if err := os.WriteFile(filepath.Join(assetsDir, "metadata_ja.yml"), []byte(*tc.overlay), 0o600); err != nil {
					t.Fatalf("write metadata_ja.yml: %v", err)
				}
			}
			if err := os.MkdirAll(filepath.Join(root, "docs", "plugins"), 0o755); err != nil {
				t.Fatalf("mkdir docs: %v", err)
			}

			err := generatePluginPage(root, "x", jaStrings)
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				for _, w := range tc.wantErr {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("error should mention %q, got: %v", w, err)
					}
				}
			} else if err != nil {
				t.Fatalf("generatePluginPage(ja): %v", err)
			}

			body, readErr := os.ReadFile(filepath.Join(root, "docs", "plugins", "x.ja.md"))
			if !tc.wantPage {
				if !os.IsNotExist(readErr) {
					t.Errorf("expected no .ja.md file, read err: %v", readErr)
				}
				return
			}
			if readErr != nil {
				t.Fatalf("read .ja.md: %v", readErr)
			}
			for _, w := range tc.wantBody {
				if !strings.Contains(string(body), w) {
					t.Errorf("generated page missing %q:\n%s", w, body)
				}
			}
			// English description must not leak through when JA overrides it.
			if strings.Contains(string(body), "English description.") {
				t.Errorf("EN description leaked into JA page:\n%s", body)
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestFormatInputRow_Inherits(t *testing.T) {
	t.Parallel()
	in := metadata.Input{Description: "Skipped repositories\n\nMore detail.", Type: "array", Inherits: "repositories_skipped"}
	ja := in
	ja.Description = "集計から除外するリポジトリ。"
	cases := []struct {
		ls   localeStrings
		in   metadata.Input
		want string
	}{
		{enStrings, in, "| <a id=\"plugin_x_skipped\"></a>`plugin_x_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped))<br><br>More detail. | — | no | array |\n"},
		{jaStrings, ja, "| <a id=\"plugin_x_skipped\"></a>`plugin_x_skipped` | 集計から除外するリポジトリ。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |\n"},
	}
	for _, tc := range cases {
		if got := formatInputRow("plugin_x_skipped", tc.in, tc.ls); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.ls.Code, got, tc.want)
		}
	}
	plain := metadata.Input{Description: "Skipped repositories", Type: "array"}
	if got := formatInputRow("plugin_x_skipped", plain, enStrings); strings.Contains(got, "inherits") {
		t.Errorf("input without inherits mentions it: %q", got)
	}
}

func fptr(f float64) *float64 { return &f }

// An input's warning follows its description, translated when the
// locale lists it.
func TestFormatInputRow_Warning(t *testing.T) {
	t.Parallel()
	in := metadata.Input{Description: "Thanks\n\nUpstream behaviour.", Type: "array", Warning: "not implemented"}
	ja := in
	ja.Description = "感謝"
	for _, tc := range []struct {
		ls   localeStrings
		in   metadata.Input
		want string
	}{
		{enStrings, in, "| <a id=\"plugin_x_thanks\"></a>`plugin_x_thanks` | Thanks (**not implemented**) | — | no | array |\n"},
		{jaStrings, ja, "| <a id=\"plugin_x_thanks\"></a>`plugin_x_thanks` | 感謝(**未実装**) | — | no | array |\n"},
	} {
		if got := formatInputRow("plugin_x_thanks", tc.in, tc.ls); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.ls.Code, got, tc.want)
		}
	}
	in.Warning = ""
	if got := formatInputRow("plugin_x_thanks", in, enStrings); strings.Contains(got, "**") {
		t.Errorf("input without a warning shows one: %q", got)
	}
}

// The habits usage snippet enables charts, which are off by default,
// in both the Action and CLI forms, so it produces the page's sample.
func TestRenderPluginPage_UsageInputs(t *testing.T) {
	t.Parallel()
	meta := metadata.Plugin{Name: "habits", Description: "Coding habits."}
	got := renderPluginPageLocale("habits", meta, nil, nil, enStrings)
	for _, want := range []string{
		"    plugin_habits: yes\n    plugin_habits_charts: yes\n",
		"  --plugin plugin_habits=yes \\\n  --plugin plugin_habits_charts=yes\n```",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered page missing %q in:\n%s", want, got)
		}
	}
}

// A number input's metadata limits and zero behaviour show in its type,
// since the action clamps to them; other types show neither.
func TestFormatInputRow_Bounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   metadata.Input
		ls   localeStrings
		want string
	}{
		{"both", metadata.Input{Type: "number", Min: fptr(1), Max: fptr(60)}, enStrings, "number (1–60)"},
		{"fractional", metadata.Input{Type: "number", Min: fptr(0), Max: fptr(7.5)}, enStrings, "number (0–7.5)"},
		{"min and zero", metadata.Input{Type: "number", Min: fptr(0), Zero: "disable"}, enStrings, "number (≥ 0; 0: no limit)"},
		{"max only", metadata.Input{Type: "number", Max: fptr(64)}, enStrings, "number (≤ 64)"},
		{"zero only", metadata.Input{Type: "number", Zero: "disable"}, enStrings, "number (0: no limit)"},
		{"zero translated", metadata.Input{Type: "number", Min: fptr(0), Max: fptr(15), Zero: "disable"}, jaStrings, "number (0–15; 0: 制限なし)"},
		{"zero untranslated passes through", metadata.Input{Type: "number", Zero: "other"}, jaStrings, "number (0: other)"},
		{"unbounded", metadata.Input{Type: "number"}, enStrings, "number"},
		{"not a number", metadata.Input{Type: "string", Min: fptr(1)}, enStrings, "string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := formatInputRow("plugin_x", tc.in, tc.ls)
			if !strings.HasSuffix(row, "| "+tc.want+" |\n") {
				t.Errorf("row = %q, want type %q", row, tc.want)
			}
		})
	}
}

// TestSampleNotRendered asserts a plugin whose sample is not in
// docs/examples/ yet gets the pending notice instead of a broken image
// link, and no gallery tile. It swaps the package-level sampleRendered,
// so it does not run in parallel.
func TestSampleNotRendered(t *testing.T) { //nolint:paralleltest // swaps sampleRendered
	saved := sampleRendered
	t.Cleanup(func() { sampleRendered = saved })
	sampleRendered = func(base string) bool { return base != "plugin-languages" }

	meta := metadata.Plugin{Name: "languages", Description: "Display language usage."}
	page := renderPluginPageLocale("languages", meta, nil, nil, enStrings)
	if strings.Contains(page, "plugin-languages.svg") || !strings.Contains(page, enStrings.SamplePendingNotice) {
		t.Errorf("page should carry the pending notice and no image:\n%s", page)
	}
	gallery := mustRenderGallery(t, enStrings)
	if strings.Contains(gallery, "plugin-languages.svg") {
		t.Errorf("gallery should leave languages out until its sample exists:\n%s", gallery)
	}
	if !strings.Contains(gallery, "plugin-activity.svg") {
		t.Errorf("gallery should keep the plugins whose samples exist:\n%s", gallery)
	}
}

// TestSampleVariants asserts a page shows the samples of its variants
// after its main one, each under the inputs that produce it, that those
// inputs exist, and that a variant not rendered yet is left out. It swaps
// the package-level sampleRendered, so it does not run in parallel.
func TestSampleVariants(t *testing.T) { //nolint:paralleltest // swaps sampleRendered
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	action, err := os.ReadFile(filepath.Join(root, "action.yml")) //nolint:gosec // path inside the repository
	if err != nil {
		t.Fatal(err)
	}
	for slug, variants := range sampleVariants {
		for _, variant := range variants {
			if _, err := os.Stat(filepath.Join(root, "docs", "examples", variant.sampleBase+".svg")); err != nil {
				t.Errorf("%s: %v", slug, err)
			}
			for _, input := range variant.inputs {
				if !strings.Contains(string(action), "\n  "+input.key+":\n") {
					t.Errorf("%s: action.yml has no input %q", slug, input.key)
				}
			}
			for _, locale := range []localeStrings{enStrings, jaStrings} {
				page := renderPluginPageLocale(slug, metadata.Plugin{Name: slug}, nil, nil, locale)
				if !strings.Contains(page, "(../examples/"+variant.sampleBase+".svg)") {
					t.Errorf("%s (%s): page does not show %s", slug, locale.Code, variant.sampleBase)
				}
			}
		}
	}

	saved := sampleRendered
	t.Cleanup(func() { sampleRendered = saved })
	sampleRendered = func(base string) bool { return base != "plugin-stargazers-worldmap" }
	page := renderPluginPageLocale("stargazers", metadata.Plugin{Name: "stargazers"}, nil, nil, enStrings)
	want := "With `plugin_stargazers_charts_type: graph`:\n\n![stargazers-graph sample](../examples/plugin-stargazers-graph.svg)\n"
	mainAt, variantAt := strings.Index(page, "plugin-stargazers.svg"), strings.Index(page, want)
	if mainAt < 0 || variantAt < mainAt {
		t.Errorf("page should show the graph variant after the main sample:\n%s", page)
	}
	if strings.Contains(page, "worldmap") {
		t.Errorf("page should leave out the variant not rendered yet:\n%s", page)
	}
}

// A string or array input lists its supported values in its type, and
// leaves out its deprecated and unsupported ones.
func TestFormatInputRow_Values(t *testing.T) {
	t.Parallel()
	in := metadata.Input{
		Description: "Mode", Type: "array", Default: "a", Values: []metadata.Scalar{"a", "b|c"},
		DeprecatedValues: []metadata.Scalar{"old"}, UnsupportedValues: []metadata.Scalar{"pdf"},
	}
	want := "| <a id=\"plugin_x_mode\"></a>`plugin_x_mode` | Mode | `a` | no | array (values: `a`, `b\\|c`) |\n"
	if got := formatInputRow("plugin_x_mode", in, enStrings); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := formatInputRow("plugin_x_mode", in, jaStrings); !strings.Contains(got, "array (値: `a`, `b\\|c`)") {
		t.Errorf("ja row = %q, want the values listed", got)
	}
}

// codeCell keeps a value inside one inline code span on one table row.
func TestCodeCell(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"css":  "`css`",
		"a|b":  "`a\\|b`",
		"a\nb": "`a b`",
		"a`b":  "``a`b``",
		"`x``": "``` `x`` ```",
	} {
		if got := codeCell(text); got != want {
			t.Errorf("codeCell(%q) = %q, want %q", text, got, want)
		}
	}
}

// descriptionCell keeps every paragraph, list item and quote of a
// description on one table row.
func TestDescriptionCell(t *testing.T) {
	t.Parallel()
	got := descriptionCell("Mode\n\nPicks how a\nchart draws:\n- `a`: one\n  - `a` again\n- `b|c`: two\n\n> ⚠️ `d` is gone\n")
	want := "Mode<br><br>Picks how a chart draws:<br>- `a`: one<br>&emsp;- `a` again<br>- `b\\|c`: two<br><br>⚠️ `d` is gone"
	if got != want {
		t.Errorf("descriptionCell =\n%q, want\n%q", got, want)
	}
}
