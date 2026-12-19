// Command check-compat diffs the inputs declared by the upstream
// lowlighter/metrics checkout (./org_repo, or -upstream) against the
// vendored copy under assets/. The intent is to enforce constitution
// principle I (upstream input compatibility): every input declared by
// an adopted upstream plugin or template MUST be reachable from the
// project's own metadata.yml, and a plugin input MUST keep upstream's
// type, default, min, max and zero unless allowedDiffs says why not. A
// zero upstream leaves unset may be declared: it documents what 0 does
// without changing it.
//
// Exit codes:
//
//	0  no diff (compatibility holds)
//	1  diff detected (compatibility broken; the report goes to stderr)
//	2  invocation / I/O error
//
// The tool intentionally does NOT diff prose such as an input's
// `description` or a plugin's `examples` — those drift naturally as
// upstream updates docs and we want to keep our reports focused on the
// behavioural surface. It does check that every relative link in a
// plugin's metadata, which gen-plugin-docs renders into docs/plugins/,
// and in a vendored plugin or template README resolves: the target
// file exists in the repository and carries the linked anchor. That
// check needs no upstream checkout.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"gopkg.in/yaml.v3"
)

// adoptedPlugins lists the upstream plugin slugs we have promised to
// remain key-compatible with (docs/scope.md §2 + core). #605 deleted
// the upstream `base` slug; the in-tree header /
// activity / repositories plugins now own its surface separately.
// header (#602) is this project's own plugin, so upstream has nothing
// to compare it with.
var adoptedPlugins = []string{
	"core",
	"languages", "activity", "achievements", "repositories",
	"isocalendar", "calendar", "habits", "stars", "topics", "starlists",
	"people", "notable", "contributors", "reactions",
	"sponsors", "sponsorships", "stargazers", "traffic",
}

// allowedDiffs lists the plugin input fields that intentionally differ
// from upstream, keyed by input then field, with the reason.
var allowedDiffs = map[string]map[string]string{
	"config_padding":     {"default": "resvg renders at the exact computed height, so the cushion for browser measurement error is not needed (#409 Phase D)"},
	"github_api_graphql": {"default": "declares the endpoint used when unset, which upstream leaves to octokit"},
	"github_api_rest":    {"default": "declares the endpoint used when unset, which upstream leaves to octokit"},

	"plugin_people_limit": {
		"max":  "the fetch stops at 10 pages of 100 people per type",
		"zero": "0 fetches up to the max, 1,000 people per type, instead of every page",
	},

	"plugin_languages_aliases":           {"type": "it lists name:alias pairs, read as a comma-separated array, so a config file can also give them as a list"},
	"plugin_starlists_languages_aliases": {"type": "it lists name:alias pairs, as plugin_languages_aliases does"},

	"plugin_activity_limit":        {"max": "the events API serves at most 300 events"},
	"plugin_activity_load":         {"max": "the events API serves at most 300 events"},
	"plugin_habits_from":           {"max": "the events API serves at most 300 events"},
	"plugin_languages_recent_load": {"max": "the events API serves at most 300 events"},

	"plugin_stargazers_days": {
		"max":  "each day adds a bar to both charts, so the window stops at about ten years to keep the card bounded",
		"zero": "0 is named account age instead of deferring to the description",
	},
}

// adoptedTemplates lists the upstream template slugs we mirror.
var adoptedTemplates = []string{"classic", "repository"}

func main() {
	repoRoot, err := findRepoRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "check-compat: %v\n", err)
		os.Exit(2)
	}
	upstream := flag.String("upstream", "", "lowlighter/metrics checkout to compare against; an error when absent (default ./org_repo, skipped when absent)")
	flag.Parse()
	root := *upstream
	if root == "" {
		root = filepath.Join(repoRoot, "org_repo")
	}
	upstreamPlugins := filepath.Join(root, "source", "plugins")
	upstreamTemplates := filepath.Join(root, "source", "templates")
	localPlugins := filepath.Join(repoRoot, "assets", "plugins")
	localTemplates := filepath.Join(repoRoot, "assets", "templates")

	diff, err := checkLinks(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "check-compat: %v\n", err)
		os.Exit(2)
	}

	if _, err := os.Stat(upstreamPlugins); err != nil {
		if *upstream != "" {
			fmt.Fprintf(os.Stderr, "check-compat: %v\n", err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "check-compat: ./org_repo not present; skip the upstream diff")
		fmt.Fprintln(os.Stderr, "             (clone lowlighter/metrics there to enable the diff)")
		// Treat absence as soft-pass: contributors without the upstream
		// checkout should not be blocked from local builds.
		report(diff, "0 broken metadata or README links")
		return
	}

	diff = append(diff, compareSet("plugin", upstreamPlugins, localPlugins, adoptedPlugins, metadata.DroppedInputs, allowedDiffs)...)
	diff = append(diff, compareSet("template", upstreamTemplates, localTemplates, adoptedTemplates, nil, nil)...)

	report(diff, fmt.Sprint("0 diff across ", len(adoptedPlugins), " plugins and ", len(adoptedTemplates), " templates, and 0 broken metadata or README links"))
}

// report prints success when diff is empty, else the diff lines to
// stderr and exits 1.
func report(diff []string, success string) {
	if len(diff) == 0 {
		fmt.Println("check-compat:", success)
		return
	}
	fmt.Fprintln(os.Stderr, "check-compat: compatibility diffs detected:")
	for _, d := range diff {
		fmt.Fprintln(os.Stderr, "  ", d)
	}
	os.Exit(1)
}

// linkTarget captures the destination of an inline markdown link,
// which may be followed by a quoted or parenthesized title, or of an
// HTML href or src attribute in double or single quotes.
var linkTarget = regexp.MustCompile(`\]\(\s*([^()\[\]\s]+)(?:\s+(?:"[^"]*"|'[^']*'|\([^()]*\)))?\s*\)|(?:href|src)=(?:"([^"]*)"|'([^']*)')`)

// urlScheme matches a link target that is an absolute URL.
var urlScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// linkSource is a file whose relative links checkLinks resolves: from
// base, with a bare `#anchor` targeting page.
type linkSource struct {
	file, base, page string
}

// linkSources lists the files checkLinks reads: each plugin's
// metadata*.yml, whose prose gen-plugin-docs renders into
// docs/plugins/<slug>[.<locale>].md, and the vendored README*.md of
// each plugin and template, which GitHub renders in place.
func linkSources(repoRoot string) ([]linkSource, error) {
	docsDir := filepath.Join(repoRoot, "docs", "plugins")
	var sources []linkSource
	metadataFiles, err := filepath.Glob(filepath.Join(repoRoot, "assets", "plugins", "*", "metadata*.yml"))
	if err != nil {
		return nil, err
	}
	for _, file := range metadataFiles {
		suffix := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "metadata"), ".yml")
		page := filepath.Base(filepath.Dir(file)) + strings.Replace(suffix, "_", ".", 1) + ".md"
		sources = append(sources, linkSource{file: file, base: docsDir, page: filepath.Join(docsDir, page)})
	}
	for _, kind := range []string{"plugins", "templates"} {
		readmes, err := filepath.Glob(filepath.Join(repoRoot, "assets", kind, "*", "README*.md"))
		if err != nil {
			return nil, err
		}
		for _, file := range readmes {
			sources = append(sources, linkSource{file: file, base: filepath.Dir(file), page: file})
		}
	}
	sort.Slice(sources, func(left, right int) bool { return sources[left].file < sources[right].file })
	return sources, nil
}

// checkLinks returns one diff line per relative link in a linkSources
// file that does not resolve: a target outside the repository, a
// target file that does not exist, or an anchor a markdown target does
// not carry. A `/path` resolves from the repository root, and a query
// such as `?plain=1` is not part of the path.
func checkLinks(repoRoot string) ([]string, error) {
	sources, err := linkSources(repoRoot)
	if err != nil {
		return nil, err
	}
	pages := map[string]string{}
	var diff []string
	for _, source := range sources {
		raw, err := os.ReadFile(source.file)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(repoRoot, source.file)
		if err != nil {
			return nil, err
		}
		for _, match := range linkTarget.FindAllStringSubmatch(string(raw), -1) {
			target := match[1] + match[2] + match[3]
			if target == "" || urlScheme.MatchString(target) {
				continue
			}
			if problem := checkLink(repoRoot, source, target, pages); problem != "" {
				diff = append(diff, fmt.Sprintf("%s: link %q: %s", filepath.ToSlash(rel), target, problem))
			}
		}
	}
	return diff, nil
}

// checkLink resolves one relative link target from source and returns
// what is wrong with it, or "". pages caches the files already read.
func checkLink(repoRoot string, source linkSource, target string, pages map[string]string) string {
	path, anchor, _ := strings.Cut(target, "#")
	path, _, _ = strings.Cut(path, "?")
	path, err := url.PathUnescape(path)
	if err != nil {
		return "malformed path"
	}
	if decoded, err := url.PathUnescape(anchor); err == nil {
		anchor = decoded
	}
	resolved := source.page
	switch {
	case strings.HasPrefix(path, "/"):
		resolved = filepath.Join(repoRoot, filepath.FromSlash(path))
	case path != "":
		resolved = filepath.Join(source.base, filepath.FromSlash(path))
	}
	if inside, err := filepath.Rel(repoRoot, resolved); err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "target outside the repository"
	}
	content, ok := pages[resolved]
	if !ok {
		body, err := os.ReadFile(resolved) //nolint:gosec // resolved is confined to the repository above.
		if err != nil {
			return "target not found"
		}
		content = string(body)
		pages[resolved] = content
	}
	// GitHub anchors a non-markdown file by line number, as #L12.
	if anchor != "" && strings.HasSuffix(resolved, ".md") && !hasAnchor(content, anchor) {
		return fmt.Sprintf("no anchor %q in the target", anchor)
	}
	return ""
}

// headingSlugStrip matches the characters GitHub drops when it turns
// a heading into an anchor.
var headingSlugStrip = regexp.MustCompile(`[^\p{L}\p{M}\p{N}_ -]`)

// hasAnchor reports whether markdown content carries anchor, as an
// HTML id attribute or as a GitHub heading anchor.
func hasAnchor(content, anchor string) bool {
	if strings.Contains(content, `id="`+anchor+`"`) {
		return true
	}
	for _, line := range strings.Split(content, "\n") {
		heading := strings.TrimLeft(line, "#")
		if heading == line || !strings.HasPrefix(heading, " ") {
			continue
		}
		slug := strings.ToLower(strings.TrimSpace(heading))
		slug = strings.ReplaceAll(headingSlugStrip.ReplaceAllString(slug, ""), " ", "-")
		if slug == anchor {
			return true
		}
	}
	return false
}

// compareSet walks every adopted slug, loads both metadata.yml copies,
// and returns one human-readable diff line per missing input not in
// dropped and, when allowed is not nil, per input field that differs
// and is not in it.
func compareSet(kind, upstreamRoot, localRoot string, adopted []string, dropped map[string]metadata.DroppedInput, allowed map[string]map[string]string) []string {
	var diff []string
	for _, name := range adopted {
		up, upDefaults, err := load(filepath.Join(upstreamRoot, name, "metadata.yml"))
		if err != nil {
			diff = append(diff, fmt.Sprintf("upstream %s %q: %v", kind, name, err))
			continue
		}
		local, localDefaults, err := load(filepath.Join(localRoot, name, "metadata.yml"))
		if err != nil {
			diff = append(diff, fmt.Sprintf("local %s %q: %v", kind, name, err))
			continue
		}
		upKeys := sortedKeys(up.Inputs)
		for _, k := range diffKeys(upKeys, sortedKeys(local.Inputs)) {
			if _, ok := dropped[k]; ok {
				continue
			}
			diff = append(diff, fmt.Sprintf("%s %q: upstream input %q missing from assets/", kind, name, k))
		}
		if allowed == nil {
			continue
		}
		for _, k := range upKeys {
			l, ok := local.Inputs[k]
			if !ok {
				continue
			}
			for _, f := range diffFields(up.Inputs[k], l, upDefaults[k], localDefaults[k]) {
				if _, ok := allowed[k][f.name]; ok {
					continue
				}
				diff = append(diff, fmt.Sprintf("%s %q: input %q %s is %s upstream, %s in assets/", kind, name, k, f.name, f.up, f.local))
			}
		}
	}
	return diff
}

// load parses one metadata.yml, and returns with it each input's
// default as compareDefault gives it.
func load(path string) (metadata.Plugin, map[string]string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from a fixed allow-list.
	if err != nil {
		return metadata.Plugin{}, nil, err
	}
	plugin, err := metadata.Parse(raw, false)
	if err != nil {
		return metadata.Plugin{}, nil, err
	}
	var doc struct {
		Inputs map[string]struct {
			Default yaml.Node `yaml:"default"`
		} `yaml:"inputs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return metadata.Plugin{}, nil, err
	}
	defaults := make(map[string]string, len(doc.Inputs))
	for key, input := range doc.Inputs {
		value, err := compareDefault(&input.Default)
		if err != nil {
			return metadata.Plugin{}, nil, fmt.Errorf("input %s default: %w", key, err)
		}
		defaults[key] = value
	}
	return plugin, defaults, nil
}

// compareDefault returns a default as compared: a scalar's text as
// written, a sequence or mapping as JSON after its kind, and "" when
// unset or null, so a null default matches upstream's "". A scalar whose text starts like a sequence or mapping value
// gets a "scalar " prefix, so no scalar equals a sequence or mapping.
// metadata keeps only scalar defaults, which is all action.yml takes.
func compareDefault(node *yaml.Node) (string, error) {
	var kind string
	switch node.Kind {
	case 0:
		return "", nil
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return "", nil
		}
		if strings.HasPrefix(node.Value, "sequence ") || strings.HasPrefix(node.Value, "mapping ") || strings.HasPrefix(node.Value, "scalar ") {
			return "scalar " + node.Value, nil
		}
		return node.Value, nil
	case yaml.SequenceNode:
		kind = "sequence"
	case yaml.MappingNode:
		kind = "mapping"
	default:
		return "", fmt.Errorf("unsupported YAML node kind %d", node.Kind)
	}
	var value any
	if err := node.Decode(&value); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return kind + " " + string(encoded), nil
}

func sortedKeys(inputs map[string]metadata.Input) []string {
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// fieldDiff is one input field whose upstream and local values differ,
// each shown quoted, or as "unset".
type fieldDiff struct {
	name, up, local string
}

// diffFields compares the input fields that change behaviour: type,
// default (given as compareDefault returns it), min, max, and zero
// when upstream declares one.
func diffFields(up, local metadata.Input, upDefault, localDefault string) []fieldDiff {
	var out []fieldDiff
	add := func(name, u, l string) {
		if u != l {
			out = append(out, fieldDiff{name: name, up: show(u), local: show(l)})
		}
	}
	add("type", up.Type, local.Type)
	add("default", upDefault, localDefault)
	add("min", bound(up.Min), bound(local.Min))
	add("max", bound(up.Max), bound(local.Max))
	if up.Zero != metadata.ZeroUnset {
		add("zero", string(up.Zero), string(local.Zero))
	}
	return out
}

func bound(f *float64) string {
	if f == nil {
		return ""
	}
	return strconv.FormatFloat(*f, 'g', -1, 64)
}

func show(s string) string {
	if s == "" {
		return "unset"
	}
	return strconv.Quote(s)
}

// diffKeys returns the keys present in want but missing from got. We
// intentionally do NOT report extra keys in got — adding a project-
// specific key is allowed (it is not a compatibility break).
func diffKeys(want, got []string) []string {
	have := make(map[string]struct{}, len(got))
	for _, k := range got {
		have[k] = struct{}{}
	}
	var missing []string
	for _, k := range want {
		if _, ok := have[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}

// findRepoRoot walks upward from CWD looking for go.mod.
func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}
