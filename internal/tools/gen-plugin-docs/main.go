// Command gen-plugin-docs emits per-plugin markdown pages under
// docs/plugins/ and refreshes the plugins-gallery AUTOGEN block
// inside README.md. Each page mixes auto-generated zones
// (regenerated on every run) and human-authored zones (preserved
// byte-identical when the markers are intact).
//
// Every plugin has an English page and a Japanese page.
//
// Usage:
//
//	go run ./internal/tools/gen-plugin-docs
//
// The repository root is detected by walking up from the cwd until a
// go.mod file is found. The tool always operates on the repo's own
// docs/plugins/ and README.md.
package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

// adoptedSlugs is the canonical list of user-facing plugin slugs that
// the docs gallery covers. It mirrors `tests/compliance/compliance_test.go::adoptedM4Plugins`
// minus the `base` / `core` infrastructure plugins and the
// `languages.recent` / `languages.indepth` sub-modes (which share the
// `languages` page). A unit test in this package asserts the two
// lists stay aligned.
var adoptedSlugs = []string{
	"achievements",
	"activity",
	"calendar",
	"contributors",
	"effort",
	"habits",
	"header",
	"isocalendar",
	"languages",
	"notable",
	"people",
	"reactions",
	"releases",
	"repositories",
	"sponsors",
	"sponsorships",
	"stargazers",
	"starlists",
	"stars",
	"topics",
	"traffic",
}

// foundationalSlugs are the infrastructure plugins that ship alongside
// the adopted user-facing plugins. They ship a doc page so their inputs
// are documented in one place even though they are excluded from the
// README gallery.
//
//   - `core`     — configuration + parallel-runner plugin; no
//     standalone visual output.
//   - `base`     — activity / community / repositories summary panels
//     (#625). Structurally foundational: emits no standalone card on
//     its own; composes the legacy `base` chrome on top of any other
//     plugin set. The panels live behind `plugin_base*` opt-in toggles.
var foundationalSlugs = []string{
	"base",
	"core",
}

// slugsWithoutSample is the set of plugin slugs whose `docs/plugins/<slug>.md`
// page intentionally omits the sample-image section. `core` has no
// standalone visual output (configuration parsing + parallel runner);
// `base` renders a real composed sample under docs/examples/plugin-base.svg
// (see scripts/samples.json) and therefore does NOT belong here.
var slugsWithoutSample = map[string]struct{}{
	"core": {},
}

// sampleOverrides maps a plugin slug to the example SVG basename (without
// the `.svg` extension, relative to docs/examples/) that best represents
// it, when that is NOT the default `plugin-<slug>` user-mode render.
//
// `contributors` is repository-mode-only: in user mode it short-circuits
// to Skipped (internal/plugins/modegate.go::RequireRepoMode) and renders
// an empty card. The representative sample is therefore the repo-mode
// `plugin-contributors-repo-contributions` render, which shows populated
// per-contributor rows (issue #448).
var sampleOverrides = map[string]string{
	"contributors": "plugin-contributors-repo-contributions",
}

// sampleVariant is a sample of a plugin with other inputs than its
// page's main sample.
type sampleVariant struct {
	sampleBase string // e.g. "plugin-stargazers-graph"
	inputs     []usageInput
}

// sampleVariants lists, per plugin slug, the samples its page shows
// below the main one: those whose inputs change how the card looks, not
// only its data. inputs are the ones that make the difference; the full
// set is in scripts/samples.json.
var sampleVariants = map[string][]sampleVariant{
	"achievements": {
		{sampleBase: "plugin-achievements-compact", inputs: []usageInput{{key: "plugin_achievements_display", value: "compact"}}},
	},
	"calendar": {
		{sampleBase: "plugin-calendar-full", inputs: []usageInput{{key: "plugin_calendar_limit", value: "0"}}},
	},
	"isocalendar": {
		{sampleBase: "plugin-isocalendar-fullyear", inputs: []usageInput{{key: "plugin_isocalendar_duration", value: "full-year"}}},
	},
	"languages": {
		{sampleBase: "plugin-languages-recent", inputs: []usageInput{{key: "plugin_languages_sections", value: "recently-used"}}},
		{sampleBase: "plugin-languages-indepth", inputs: []usageInput{{key: "plugin_languages_indepth", value: "yes"}}},
	},
	"notable": {
		{sampleBase: "plugin-notable-indepth", inputs: []usageInput{
			{key: "plugin_notable_indepth", value: "yes"},
			{key: "plugin_notable_repositories", value: "yes"},
		}},
	},
	"people": {
		{sampleBase: "plugin-people-repo-types", inputs: []usageInput{
			{key: "template", value: "repository"},
			{key: "repo", value: "flash-attention-prebuild-wheels"},
			{key: "plugin_people_types", value: "stargazers, watchers, contributors"},
		}},
	},
	"repositories": {
		{sampleBase: "plugin-repositories-pinned", inputs: []usageInput{{key: "plugin_repositories_pinned", value: "6"}}},
	},
	"stargazers": {
		{sampleBase: "plugin-stargazers-graph", inputs: []usageInput{{key: "plugin_stargazers_charts_type", value: "graph"}}},
		{sampleBase: "plugin-stargazers-worldmap", inputs: []usageInput{{key: "plugin_stargazers_worldmap", value: "yes"}}},
	},
}

// variantTile represents a plugin variant that ships a visually distinct
// render worth its own tile in the README gallery. Variants do not have
// their own doc page — the caption links back to the parent plugin's
// page.
type variantTile struct {
	parentSlug  string // e.g. "stargazers"
	variantName string // e.g. "worldmap"
	sampleBase  string // e.g. "plugin-stargazers-worldmap"
}

// galleryVariants are the extra gallery tiles rendered after the main
// per-plugin thumbnails. Kept in a small list so the README gallery
// stays readable while still surfacing high-signal variants.
var galleryVariants = []variantTile{
	{parentSlug: "stargazers", variantName: "graph", sampleBase: "plugin-stargazers-graph"},
	{parentSlug: "stargazers", variantName: "worldmap", sampleBase: "plugin-stargazers-worldmap"},
}

// sampleRendered reports whether docs/examples/<base>.svg exists. A
// plugin page links its sample, and the README gallery shows the
// plugin's tile, only once it does: the
// regen-doc-samples workflow renders the samples scripts/samples.json
// lists on main, so a new plugin's first sample lands after the plugin
// does, and the workflow regenerates these docs with it. run points it
// at the repository; tests keep the default, which finds every sample.
var sampleRendered = func(string) bool { return true }

// sampleImageBase returns the example SVG basename (without `.svg`) used
// for the given plugin slug in docs pages and the README gallery.
func sampleImageBase(slug string) string {
	if override, ok := sampleOverrides[slug]; ok {
		return override
	}
	return "plugin-" + slug
}

var check = flag.Bool("check", false, "fail if generated documentation is stale without writing files")

func main() {
	flag.Parse()
	root, err := repoRoot()
	if err != nil {
		fail("repo root: %v", err)
	}
	if err := run(root); err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gen-plugin-docs: "+format+"\n", args...)
	os.Exit(1)
}

func run(root string) error {
	sampleRendered = func(base string) bool {
		_, err := os.Stat(filepath.Join(root, "docs", "examples", base+".svg"))
		return err == nil
	}
	allSlugs := append(append([]string(nil), adoptedSlugs...), foundationalSlugs...)
	for _, slug := range allSlugs {
		if err := generatePluginPage(root, slug, enStrings); err != nil {
			return fmt.Errorf("plugin %s (en): %w", slug, err)
		}
		if err := generatePluginPage(root, slug, jaStrings); err != nil {
			return fmt.Errorf("plugin %s (ja): %w", slug, err)
		}
	}
	if err := updateWASMPluginDocs(root); err != nil {
		return err
	}
	return updateReadme(root)
}

func loadMetadata(path string, strict bool) (metadata.Plugin, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled paths inside the project tree
	if err != nil {
		return metadata.Plugin{}, err
	}
	meta, err := metadata.Parse(raw, strict)
	if err != nil {
		return metadata.Plugin{}, fmt.Errorf("%s: %w", path, err)
	}
	return meta, nil
}

// Replace prose only. Types, defaults and input order come from metadata.yml.
func applyTranslation(base, overlay metadata.Plugin) (metadata.Plugin, error) {
	for _, key := range slices.Sorted(maps.Keys(overlay.Inputs)) {
		if _, ok := base.Inputs[key]; !ok {
			return metadata.Plugin{}, fmt.Errorf("unknown input %s", key)
		}
	}
	if strings.TrimSpace(overlay.Description) == "" {
		return metadata.Plugin{}, fmt.Errorf("missing plugin description")
	}
	base.Description = overlay.Description
	base.Inputs = maps.Clone(base.Inputs)
	for _, key := range slices.Sorted(maps.Keys(base.Inputs)) {
		input := base.Inputs[key]
		input.Description = overlay.Inputs[key].Description
		if strings.TrimSpace(input.Description) == "" {
			return metadata.Plugin{}, fmt.Errorf("missing description for %s", key)
		}
		if input.Warning != "" && jaStrings.Warnings[input.Warning] == "" {
			return metadata.Plugin{}, fmt.Errorf("missing Japanese warning for %s: %s", key, input.Warning)
		}
		if input.Zero != metadata.ZeroUnset && jaStrings.ZeroBehaviours[input.Zero] == "" {
			return metadata.Plugin{}, fmt.Errorf("missing Japanese zero behaviour for %s: %s", key, input.Zero)
		}
		base.Inputs[key] = input
	}
	return base, nil
}

// pluginPagePath returns the docs/plugins/<slug>[<suffix>].md path for
// the requested locale. English uses no suffix (canonical); Japanese
// uses the `.ja` suffix.
func pluginPagePath(root, slug string, ls localeStrings) string {
	return filepath.Join(root, "docs", "plugins", slug+ls.FileSuffix+".md")
}

// generatePluginPage writes docs/plugins/<slug>[.ja].md for the given
// locale. Existing human-authored zones (outside AUTOGEN markers) are
// preserved.
func generatePluginPage(root, slug string, ls localeStrings) error {
	out, page, existing, err := pluginPage(root, slug, ls)
	if err != nil {
		return err
	}
	if page == string(existing) {
		return nil
	}
	if *check {
		return fmt.Errorf("%s is missing or stale; run `mise run docs`", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return err
	}
	return os.WriteFile(out, []byte(page), 0o600)
}

// pluginPage renders the page generatePluginPage writes to out, and
// returns the page already there.
func pluginPage(root, slug string, ls localeStrings) (out, page string, existing []byte, err error) {
	dir := filepath.Join(root, "assets", "plugins", slug)
	meta, err := loadMetadata(filepath.Join(dir, "metadata.yml"), false)
	if err != nil {
		return "", "", nil, err
	}
	if ls.Code == "ja" {
		path := filepath.Join(dir, "metadata_ja.yml")
		overlay, err := loadMetadata(path, true)
		if err != nil {
			return "", "", nil, err
		}
		meta, err = applyTranslation(meta, overlay)
		if err != nil {
			return "", "", nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	out = pluginPagePath(root, slug, ls)
	existing, _ = os.ReadFile(out) //nolint:gosec // missing file is fine — first-gen path
	return out, renderPluginPageLocale(slug, meta, meta.InputOrder, existing, ls), existing, nil
}

// renderPluginPage is the English-locale entry point used by tests and
// callers that do not need locale awareness. It preserves the historic
// 4-arg signature (`slug`, `meta`, `inputKeys`, `existing`) so existing
// unit tests continue to compile unchanged.
func renderPluginPage(slug string, meta metadata.Plugin, inputKeys []string, existing []byte) string {
	return renderPluginPageLocale(slug, meta, inputKeys, existing, enStrings)
}

// renderPluginPageLocale emits the full markdown for one plugin in the
// requested locale. When `existing` is non-empty, the human-authored
// zones (the three prose sections between AUTOGEN blocks: "When to
// use", "Requirements", "Notes") are pulled forward. Section headings
// are drawn from `ls`, so the same preserve-around-AUTOGEN flow works
// for both English and Japanese pages.
func renderPluginPageLocale(slug string, meta metadata.Plugin, inputKeys []string, existing []byte, ls localeStrings) string {
	whenSection, requirementsSection, pitfallsSection := extractHumanZonesLocale(string(existing), ls)

	var b strings.Builder
	// AUTOGEN: title + description
	b.WriteString("<!-- AUTOGEN_START: title-and-description -->\n")
	fmt.Fprintf(&b, "# %s: %s\n\n", ls.PluginHeading, slug)
	desc := firstParagraph(meta.Description)
	if desc == "" {
		desc = defaultDescription(slug)
	}
	b.WriteString(desc)
	b.WriteString("\n<!-- AUTOGEN_END: title-and-description -->\n\n")

	// Sample image (skipped for slugs that produce no standalone visual
	// output, e.g. `core` — it implements configuration parsing and the
	// parallel plugin runner, with no card of its own).
	fmt.Fprintf(&b, "## %s\n\n", ls.SampleHeading)
	if _, skip := slugsWithoutSample[slug]; skip {
		b.WriteString(ls.NoStandaloneSampleNotice)
		b.WriteString("\n\n")
	} else if !sampleRendered(sampleImageBase(slug)) {
		b.WriteString(ls.SamplePendingNotice)
		b.WriteString("\n\n")
	} else {
		fmt.Fprintf(&b, "![%s sample](../examples/%s.svg)\n\n", slug, sampleImageBase(slug))
		fmt.Fprintf(&b, "> %s\n\n", ls.SampleCaption)
	}
	for _, variant := range sampleVariants[slug] {
		if !sampleRendered(variant.sampleBase) {
			continue
		}
		inputs := make([]string, 0, len(variant.inputs))
		for _, input := range variant.inputs {
			inputs = append(inputs, "`"+input.key+": "+input.value+"`")
		}
		fmt.Fprintf(&b, ls.VariantIntro+"\n\n", strings.Join(inputs, ls.VariantInputSeparator))
		fmt.Fprintf(&b, "![%s sample](../examples/%s.svg)\n\n", strings.TrimPrefix(variant.sampleBase, "plugin-"), variant.sampleBase)
	}

	// Human-authored: when-to-use. Skip the header entirely when no
	// prose exists so the page does not show an empty heading.
	if whenSection != "" {
		fmt.Fprintf(&b, "## %s\n\n", ls.WhenToUseHeading)
		b.WriteString(whenSection)
		b.WriteString("\n\n")
	}

	// AUTOGEN: config table
	b.WriteString("<!-- AUTOGEN_START: config-table -->\n")
	fmt.Fprintf(&b, "## %s\n\n", ls.InputsHeading)
	if len(inputKeys) == 0 {
		b.WriteString(ls.NoInputsNotice)
		b.WriteString("\n")
	} else {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			ls.InputColName, ls.InputColDesc, ls.InputColDefault, ls.InputColRequired, ls.InputColType)
		b.WriteString("| ----- | ----------- | ------- | -------- | ---- |\n")
		for _, k := range inputKeys {
			in := meta.Inputs[k]
			b.WriteString(formatInputRow(k, in, ls))
		}
	}
	b.WriteString("<!-- AUTOGEN_END: config-table -->\n\n")

	// AUTOGEN: usage snippet
	b.WriteString("<!-- AUTOGEN_START: usage-snippet -->\n")
	fmt.Fprintf(&b, "## %s\n\n", ls.UsageHeading)
	switch slug {
	case "core":
		// `core` is the configuration / parallel-runner plugin. It is
		// never toggled on/off; users interact with it by supplying the
		// global inputs documented in the table above (`template`,
		// `config_*`, `optimize`, etc.).
		fmt.Fprintf(&b, "### %s\n\n", ls.GHActionSubheading)
		b.WriteString("```yaml\n")
		b.WriteString("- uses: mjun0812/github-metrics@v6\n")
		b.WriteString("  with:\n")
		b.WriteString("    user: <your-login>\n")
		b.WriteString("    token: ${{ secrets.METRICS_TOKEN }}\n")
		b.WriteString("    template: classic\n")
		b.WriteString("    config_timezone: Asia/Tokyo\n")
		b.WriteString("    config_output: svg\n")
		b.WriteString("```\n\n")
		fmt.Fprintf(&b, "### %s\n\n", ls.CLISubheading)
		b.WriteString("```sh\n")
		b.WriteString("# export GITHUB_TOKEN=$(gh auth token)\n")
		b.WriteString("metrics-cli --user <your-login> \\\n")
		b.WriteString("  --template classic \\\n")
		b.WriteString("  --output svg --filename github-metrics.svg \\\n")
		b.WriteString("  --plugin config_timezone=Asia/Tokyo\n")
		b.WriteString("```\n")
	default:
		fmt.Fprintf(&b, "### %s\n\n", ls.GHActionSubheading)
		b.WriteString("```yaml\n")
		b.WriteString("- uses: mjun0812/github-metrics@v6\n")
		b.WriteString("  with:\n")
		b.WriteString("    user: <your-login>\n")
		b.WriteString("    token: ${{ secrets.METRICS_TOKEN }}\n")
		fmt.Fprintf(&b, "    plugin_%s: yes\n", slug)
		for _, extra := range usageInputs[slug] {
			fmt.Fprintf(&b, "    %s: %s\n", extra.key, extra.value)
		}
		b.WriteString("```\n\n")
		fmt.Fprintf(&b, "### %s\n\n", ls.CLISubheading)
		b.WriteString("```sh\n")
		b.WriteString("# export GITHUB_TOKEN=$(gh auth token)\n")
		b.WriteString("metrics-cli --user <your-login> \\\n")
		b.WriteString("  --output svg --filename - \\\n")
		fmt.Fprintf(&b, "  --plugin plugin_%s=yes", slug)
		for _, extra := range usageInputs[slug] {
			fmt.Fprintf(&b, " \\\n  --plugin %s=%s", extra.key, extra.value)
		}
		b.WriteString("\n```\n")
	}
	b.WriteString("<!-- AUTOGEN_END: usage-snippet -->\n\n")

	// Human-authored: Requirements. Lives between the usage-snippet
	// AUTOGEN block and the "Notes" heading and is preserved verbatim
	// when `existing` already contains one. For the foundational `base`
	// and `core` plugins we inject a canonical first-gen paragraph so
	// the page is self-explanatory without manual editing.
	if requirementsSection != "" {
		fmt.Fprintf(&b, "## %s\n\n", ls.RequirementsHeading)
		b.WriteString(requirementsSection)
		b.WriteString("\n\n")
	} else if req := defaultRequirements(slug, ls); req != "" {
		fmt.Fprintf(&b, "## %s\n\n", ls.RequirementsHeading)
		b.WriteString(req)
		b.WriteString("\n\n")
	}

	// Human-authored: notes. Skip the header entirely when empty.
	if pitfallsSection != "" {
		fmt.Fprintf(&b, "## %s\n\n", ls.NotesHeading)
		b.WriteString(pitfallsSection)
		b.WriteString("\n\n")
	}

	// References
	fmt.Fprintf(&b, "## %s\n\n", ls.ReferencesHeading)
	fmt.Fprintf(&b, "- [`action.yml`](../../action.yml) — %s\n", ls.RefActionYml)
	fmt.Fprintf(&b, "- [`assets/plugins/%s/metadata.yml`](../../assets/plugins/%s/metadata.yml) — %s\n", slug, slug, ls.RefMetadataYml)
	if len(meta.Supports) > 0 {
		fmt.Fprintf(&b, "- %s: %s\n", ls.RefSupports, strings.Join(meta.Supports, ", "))
	}
	if len(meta.Scopes) > 0 {
		fmt.Fprintf(&b, "- %s: %s\n", ls.RefScopes, strings.Join(meta.Scopes, ", "))
	}

	return b.String()
}

// usageInput is an input set alongside plugin_<slug> in a plugin's
// usage snippet.
type usageInput struct {
	key, value string
}

// usageInputs lists, per plugin slug, the inputs its usage snippet sets
// besides plugin_<slug>, so the snippet produces the page's sample.
var usageInputs = map[string][]usageInput{
	"effort": {{key: "repositories_private", value: "exclude"}},
	"habits": {{key: "plugin_habits_charts", value: "yes"}},
}

// formatInputRow renders a single row in the input config table. The
// description's first paragraph comes first, followed by the inherits
// and warning notes, then its other paragraphs, which an input that is
// not implemented leaves out as they describe upstream's behaviour. The
// input cell carries an anchor named after the input, so metadata
// descriptions can link to an input as `<slug>.md#<input>`.
func formatInputRow(key string, in metadata.Input, ls localeStrings) string {
	desc, details, _ := strings.Cut(descriptionCell(in.Description), "<br><br>")
	if desc == "" {
		desc = ls.NoDescriptionPlaceholder
	}
	if in.Inherits != "" {
		desc += fmt.Sprintf(ls.InheritsNote, "[`"+in.Inherits+"`](core"+ls.FileSuffix+".md#"+in.Inherits+")")
	}
	if in.Warning != "" {
		warning := in.Warning
		if tr, ok := ls.Warnings[warning]; ok {
			warning = tr
		}
		desc += fmt.Sprintf(ls.WarningNote, warning)
	}
	if details != "" && in.Warning != "not implemented" {
		desc += "<br><br>" + details
	}

	def := formatDefault(in.Default)
	// Collapse newlines that appear in multi-line JSON / YAML defaults
	// (e.g. `plugin_contributors_categories`) so the table row stays on
	// a single line; trim surrounding whitespace introduced by YAML
	// folding.
	def = strings.Join(strings.Fields(def), " ")
	def = strings.ReplaceAll(def, "|", `\|`)
	defCell := noDefault
	if def != "" {
		defCell = "`" + def + "`"
	}
	req := ls.NoLabel
	if in.Required {
		req = ls.YesLabel
	}
	typ := in.Type
	if typ == "" {
		typ = "string"
	}
	typ += formatBounds(in, ls) + formatValues(in, ls)
	return fmt.Sprintf("| <a id=\"%s\"></a>`%s` | %s | %s | %s | %s |\n", key, key, desc, defCell, req, typ)
}

// formatValues lists the values a string or array input allows for the
// type column: " (values: `a`, `b`)".
func formatValues(in metadata.Input, ls localeStrings) string {
	if len(in.Values) == 0 {
		return ""
	}
	values := make([]string, 0, len(in.Values))
	for _, value := range in.Values {
		values = append(values, codeCell(string(value)))
	}
	return " (" + fmt.Sprintf(ls.ValuesNote, strings.Join(values, ", ")) + ")"
}

// codeCell renders text as inline code inside a Markdown table cell:
// a pipe is escaped, line breaks become spaces, and the code span's
// fence is one backtick longer than any run of backticks in text,
// padded with spaces when text starts or ends with one.
func codeCell(text string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "|", `\|`)), " ")
	longest, run := 0, 0
	for _, char := range text {
		if char == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if longest > 0 && (strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`")) {
		text = " " + text + " "
	}
	return fence + text + fence
}

// formatBounds renders a number input's limits and zero behaviour for
// the type column: " (1–60)", " (≥ 0; 0: disable)", " (≤ 64)".
func formatBounds(in metadata.Input, ls localeStrings) string {
	if in.Type != "number" {
		return ""
	}
	var parts []string
	switch {
	case in.Min != nil && in.Max != nil:
		parts = append(parts, fmt.Sprintf("%g–%g", *in.Min, *in.Max))
	case in.Min != nil:
		parts = append(parts, fmt.Sprintf("≥ %g", *in.Min))
	case in.Max != nil:
		parts = append(parts, fmt.Sprintf("≤ %g", *in.Max))
	}
	if in.Zero != metadata.ZeroUnset {
		zero := string(in.Zero)
		if tr, ok := ls.ZeroBehaviours[in.Zero]; ok {
			zero = tr
		}
		parts = append(parts, fmt.Sprintf(ls.ZeroNote, zero))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

// noDefault is the default column's cell for an input whose default is
// empty: it has none.
const noDefault = "—"

// formatDefault shows a default as written, with YAML's true/false as
// the yes/no the other boolean defaults use.
func formatDefault(d metadata.Scalar) string {
	switch d {
	case "true":
		return "yes"
	case "false":
		return "no"
	}
	return string(d)
}

// defaultRequirements returns the first-gen Requirements paragraph for
// the foundational `core` / `base` plugins in the given locale. Returns
// "" for every other slug — the 19 adopted plugins have Requirements
// text that landed hand-written in PR #410 and is pulled forward from
// the existing file via extractHumanZones rather than emitted here.
//
// The function is locale-aware on purpose: if a JA overlay lands for
// `base` / `core`, the JA page for these two foundational slugs still
// picks up its canonical Requirements paragraph (in Japanese) on the
// first regeneration. Without the JA branch below, PR #774's overlay
// pipeline would silently ship JA pages for `base` / `core` with the
// Requirements section blank — the exact latent trap the code review
// flagged.
func defaultRequirements(slug string, ls localeStrings) string {
	switch ls.Code {
	case "en":
		switch slug {
		case "core":
			return "Core has no standalone visual output; this page documents its inputs only. The plugin implements global configuration parsing (template selection, timezone, animations, output format, etc.) and the parallel plugin runner that drives every other plugin. There are no API scopes or render prerequisites of its own — every other plugin in this repository depends on `core` having populated `data.Config` before it runs."
		case "base":
			return "Base reads `Provider.Profile(ctx)`, the user's contribution totals via `Provider.UserContributions(ctx)`, and `Provider.RepositorySummary(ctx)` from the shared `internal/dataprovider`. All are populated lazily by the standard GraphQL user/organization, `contributionsCollection` and repositories paging queries — no extra API scopes beyond `public_access` are required. The plugin emits no standalone card on its own; its two panels (gated by `chrome_activity` / `chrome_community` and `chrome_repositories` from `assets/plugins/chrome/metadata.yml`, #640) compose with any other plugin selection to restore the legacy `base` chrome look."
		}
	case "ja":
		switch slug {
		case "core":
			return "`core` は単独の視覚出力を持たず、このページはその入力設定を記載するためのものです。テンプレート選択・タイムゾーン・アニメーション・出力形式などのグローバル設定の解析と、他のすべてのプラグインを駆動する並列プラグインランナーを実装しています。API スコープや描画上の前提はありません。ただし、他のすべてのプラグインは `core` が `data.Config` を構築済みであることを前提に動作します。"
		case "base":
			return "`base` は共有の `internal/dataprovider` から `Provider.Profile(ctx)`、ユーザーのコントリビューション集計 (`Provider.UserContributions(ctx)`)、`Provider.RepositorySummary(ctx)` を参照します。いずれも標準の GraphQL user/organization、`contributionsCollection`、repositories ページングクエリで遅延的に構築されるため、`public_access` を超える API スコープは不要です。単独のカードは描画せず、2 つのパネル (`assets/plugins/chrome/metadata.yml` の `chrome_activity` / `chrome_community` および `chrome_repositories` で切り替え、#640) が他のプラグインの選択結果に合成され、従来の `base` chrome の見た目を復元します。"
		}
	}
	return ""
}

// English metadata may omit a description. Japanese descriptions are required.
func defaultDescription(slug string) string {
	switch slug {
	case "core":
		return "`core` is the configuration plugin: it parses the global `config_*` / `template` / `optimize` inputs into `data.Config` and drives the parallel runner that fans every other plugin out across workers. It has no card of its own — every visible output comes from another plugin running on top of the state `core` produces."
	case "base":
		return "`base` restores the activity / community / repositories summary panels that originally lived in the upstream `base` chrome (deleted by the #623 refactor). The panels read aggregated counters from the shared `internal/dataprovider`, so enabling them adds no GitHub API calls beyond what other plugins already trigger."
	}
	return fmt.Sprintf("`%s` plugin output for GitHub metrics.", slug)
}

// descriptionCell renders a description inside one Markdown table cell:
// paragraphs are separated by a blank line's worth of <br>, each list
// item and each line of a quote starts on its own line, a nested list
// item indented by an em space for every two spaces before it, the quote
// marker is dropped, other lines join with a space, and a pipe is
// escaped.
func descriptionCell(description string) string {
	var paragraphs []string
	for _, paragraph := range strings.Split(strings.TrimSpace(description), "\n\n") {
		var cell strings.Builder
		for _, line := range strings.Split(paragraph, "\n") {
			indent := len(line) - len(strings.TrimLeft(line, " "))
			line = strings.TrimSpace(line)
			quoted := strings.HasPrefix(line, ">")
			if quoted {
				line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
			}
			switch {
			case line == "":
				continue
			case cell.Len() == 0:
			case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
				cell.WriteString("<br>" + strings.Repeat("&emsp;", indent/2))
			case quoted:
				cell.WriteString("<br>")
			default:
				cell.WriteString(" ")
			}
			cell.WriteString(line)
		}
		if cell.Len() > 0 {
			paragraphs = append(paragraphs, strings.ReplaceAll(cell.String(), "|", `\|`))
		}
	}
	return strings.Join(paragraphs, "<br><br>")
}

// firstParagraph returns the leading non-empty paragraph (text up to
// the first blank line) trimmed of surrounding whitespace.
func firstParagraph(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "\n\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// humanZoneRegex bundles the three compiled regexes used to extract
// the human-authored zones from a previously-generated page. Each
// locale gets its own set because the heading text is localized (e.g.
// `## Requirements` vs `## 前提条件`).
type humanZoneRegex struct {
	when         *regexp.Regexp
	requirements *regexp.Regexp
	pitfalls     *regexp.Regexp
}

// newHumanZoneRegex compiles the three human-zone regexes for the
// given locale. The AUTOGEN marker text is locale-invariant; only the
// heading names vary.
//
// Three human-authored zones live in a previously-generated page:
//  1. When-to-use   — between title-and-description and the
//     config-table AUTOGEN block.
//  2. Requirements  — between the usage-snippet AUTOGEN block and
//     the next heading (Notes or References when Notes is absent).
//     Optional.
//  3. Notes         — between Requirements (or the usage-snippet
//     block when Requirements is absent) and References.
func newHumanZoneRegex(ls localeStrings) humanZoneRegex {
	when := regexp.MustCompile(`(?s)## ` +
		regexp.QuoteMeta(ls.WhenToUseHeading) +
		`\s*\n+(.*?)\n+<!-- AUTOGEN_START: config-table -->`)
	requirements := regexp.MustCompile(`(?s)## ` +
		regexp.QuoteMeta(ls.RequirementsHeading) +
		`\s*\n+(.*?)\n+## (?:` +
		regexp.QuoteMeta(ls.NotesHeading) + `|` +
		regexp.QuoteMeta(ls.ReferencesHeading) + `)`)
	pitfalls := regexp.MustCompile(`(?s)## ` +
		regexp.QuoteMeta(ls.NotesHeading) +
		`\s*\n+(.*?)\n+## ` +
		regexp.QuoteMeta(ls.ReferencesHeading))
	return humanZoneRegex{when: when, requirements: requirements, pitfalls: pitfalls}
}

// extractHumanZonesLocale returns the prose that lives in the three
// human-authored sections of a previously-generated page, using
// locale-aware heading regexes.
func extractHumanZonesLocale(existing string, ls localeStrings) (when, requirements, pitfalls string) {
	if existing == "" {
		return "", "", ""
	}
	rx := newHumanZoneRegex(ls)
	if m := rx.when.FindStringSubmatch(existing); len(m) == 2 {
		when = strings.TrimSpace(m[1])
	}
	if m := rx.requirements.FindStringSubmatch(existing); len(m) == 2 {
		requirements = strings.TrimSpace(m[1])
	}
	if m := rx.pitfalls.FindStringSubmatch(existing); len(m) == 2 {
		pitfalls = strings.TrimSpace(m[1])
	}
	return when, requirements, pitfalls
}

// ---------- README plugins-gallery ----------

var (
	galleryMarkerStart = "<!-- AUTOGEN_START: plugins-gallery -->"
	galleryMarkerEnd   = "<!-- AUTOGEN_END: plugins-gallery -->"
	galleryBlockRe     = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(galleryMarkerStart) + `.*?` + regexp.QuoteMeta(galleryMarkerEnd))
)

// readmeNames are the root READMEs that carry the plugins gallery.
var readmeNames = []string{"README.md", "README_ja.md"}

func updateReadme(root string) error {
	for _, name := range readmeNames {
		raw, updated, err := renderReadme(root, name)
		if err != nil {
			return err
		}
		path := filepath.Join(root, name)
		if updated == raw {
			continue
		}
		if *check {
			return fmt.Errorf("%s gallery is stale; run `mise run docs`", name)
		}
		if err := os.WriteFile(path, []byte(updated), 0o600); err != nil { //nolint:gosec // operator-controlled README path
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

// renderReadme returns the root README name as it is and with its
// plugins gallery regenerated.
func renderReadme(root, name string) (raw, updated string, err error) {
	suffix := ""
	if name == "README_ja.md" {
		suffix = jaStrings.FileSuffix
	}
	content, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // operator-controlled paths inside the project tree
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", name, err)
	}
	updated, err = mergeReadme(string(content), renderGallery(suffix))
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", name, err)
	}
	return string(content), updated, nil
}

func mergeReadme(content, gallery string) (string, error) {
	// Gallery block.
	if galleryBlockRe.MatchString(content) {
		content = galleryBlockRe.ReplaceAllStringFunc(content, func(_ string) string { return gallery })
	} else {
		// Insert directly under the "## Plugins" heading, before the
		// existing Data source table. Language-agnostic: both README.md
		// and README_ja.md keep "## Plugins" as the anchor heading.
		anchor := "## Plugins\n"
		idx := strings.Index(content, anchor)
		if idx < 0 {
			return "", fmt.Errorf("README gallery anchor (%q) not found", "## Plugins")
		}
		insertAt := idx + len(anchor)
		content = content[:insertAt] + "\n" + gallery + "\n" + content[insertAt:]
	}

	return content, nil
}

// galleryTile is one cell of the README plugin gallery. Populated once
// per adopted plugin plus once per entry in `galleryVariants`, then
// chunked into three-column rows.
type galleryTile struct {
	// altText is the img alt attribute; also the anchor text of the
	// thumbnail link.
	altText string
	// sampleBase is the docs/examples/<sampleBase>.svg thumbnail source.
	sampleBase string
	// caption is the markdown-formatted cell label rendered under the
	// thumbnail (e.g. `` [`stargazers`](docs/plugins/stargazers.md) `` or
	// `` [`stargazers` — worldmap](docs/plugins/stargazers.md) ``).
	caption string
	// href is the click target for both the thumbnail and the caption.
	href string
}

func renderGallery(suffix string) string {
	slugs := append([]string(nil), adoptedSlugs...)
	sort.Strings(slugs)

	tiles := make([]galleryTile, 0, len(slugs)+len(galleryVariants))
	for _, s := range slugs {
		if !sampleRendered(sampleImageBase(s)) {
			continue
		}
		tiles = append(tiles, galleryTile{
			altText:    s,
			sampleBase: sampleImageBase(s),
			caption:    fmt.Sprintf("[`%s`](docs/plugins/%s%s.md)", s, s, suffix),
			href:       fmt.Sprintf("docs/plugins/%s%s.md", s, suffix),
		})
	}
	for _, v := range galleryVariants {
		tiles = append(tiles, galleryTile{
			altText:    fmt.Sprintf("%s %s", v.parentSlug, v.variantName),
			sampleBase: v.sampleBase,
			caption:    fmt.Sprintf("[`%s` — %s](docs/plugins/%s%s.md)", v.parentSlug, v.variantName, v.parentSlug, suffix),
			href:       fmt.Sprintf("docs/plugins/%s%s.md", v.parentSlug, suffix),
		})
	}

	var b strings.Builder
	b.WriteString(galleryMarkerStart)
	b.WriteString("\n")
	b.WriteString("| | | |\n")
	b.WriteString("|:---:|:---:|:---:|\n")

	for i := 0; i < len(tiles); i += 3 {
		// Thumbnail row.
		b.WriteString("|")
		for c := 0; c < 3; c++ {
			if i+c >= len(tiles) {
				b.WriteString(" |")
				continue
			}
			t := tiles[i+c]
			fmt.Fprintf(&b, " [![%s](docs/examples/%s.svg)](%s) |", t.altText, t.sampleBase, t.href)
		}
		b.WriteString("\n")
		// Caption row.
		b.WriteString("|")
		for c := 0; c < 3; c++ {
			if i+c >= len(tiles) {
				b.WriteString(" |")
				continue
			}
			fmt.Fprintf(&b, " %s |", tiles[i+c].caption)
		}
		b.WriteString("\n")
	}
	b.WriteString(galleryMarkerEnd)
	return b.String()
}

// ---------- repoRoot ----------

func repoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := cwd; dir != "" && dir != "/"; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
	}
	return "", fmt.Errorf("could not find go.mod above %s", cwd)
}
