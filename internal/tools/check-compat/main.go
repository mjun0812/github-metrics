// Command check-compat diffs the inputs declared by the upstream
// lowlighter/metrics checkout (./org_repo, or -upstream) against the
// vendored copy under assets/. The intent is to enforce constitution
// principle I (upstream input compatibility): every input declared by
// an adopted upstream plugin or template MUST be reachable from the
// project's own metadata.yml, and a plugin input MUST keep upstream's
// type, default, min, max and zero unless allowedDiffs says why not.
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
// behavioural surface.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/mjun0812/github-metrics/internal/metadata"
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

// droppedInputs lists the upstream plugin inputs that assets/ drops on
// purpose, with the reason.
var droppedInputs = map[string]string{
	"config_presets": "presets are not implemented (docs/configuration.md)",
}

// allowedDiffs lists the plugin input fields that intentionally differ
// from upstream, keyed by input then field, with the reason.
var allowedDiffs = map[string]map[string]string{
	"config_padding":     {"default": "resvg renders at the exact computed height, so the cushion for browser measurement error is not needed (#409 Phase D)"},
	"github_api_graphql": {"default": "declares the endpoint used when unset, which upstream leaves to octokit"},
	"github_api_rest":    {"default": "declares the endpoint used when unset, which upstream leaves to octokit"},

	"plugin_activity_limit":        {"max": "the events API serves at most 300 events"},
	"plugin_activity_load":         {"max": "the events API serves at most 300 events"},
	"plugin_habits_from":           {"max": "the events API serves at most 300 events"},
	"plugin_languages_recent_load": {"max": "the events API serves at most 300 events"},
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

	if _, err := os.Stat(upstreamPlugins); err != nil {
		if *upstream != "" {
			fmt.Fprintf(os.Stderr, "check-compat: %v\n", err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "check-compat: ./org_repo not present; skip")
		fmt.Fprintln(os.Stderr, "             (clone lowlighter/metrics there to enable the diff)")
		// Treat absence as soft-pass: contributors without the upstream
		// checkout should not be blocked from local builds.
		os.Exit(0)
	}

	diff := compareSet("plugin", upstreamPlugins, localPlugins, adoptedPlugins, droppedInputs, allowedDiffs)
	diff = append(diff, compareSet("template", upstreamTemplates, localTemplates, adoptedTemplates, nil, nil)...)

	if len(diff) == 0 {
		fmt.Println("check-compat: 0 diff across", len(adoptedPlugins), "plugins and", len(adoptedTemplates), "templates")
		return
	}
	fmt.Fprintln(os.Stderr, "check-compat: compatibility diffs detected:")
	for _, d := range diff {
		fmt.Fprintln(os.Stderr, "  ", d)
	}
	os.Exit(1)
}

// compareSet walks every adopted slug, loads both metadata.yml copies,
// and returns one human-readable diff line per missing input not in
// dropped and, when allowed is not nil, per input field that differs
// and is not in it.
func compareSet(kind, upstreamRoot, localRoot string, adopted []string, dropped map[string]string, allowed map[string]map[string]string) []string {
	var diff []string
	for _, name := range adopted {
		up, err := load(filepath.Join(upstreamRoot, name, "metadata.yml"))
		if err != nil {
			diff = append(diff, fmt.Sprintf("upstream %s %q: %v", kind, name, err))
			continue
		}
		local, err := load(filepath.Join(localRoot, name, "metadata.yml"))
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
			for _, f := range diffFields(up.Inputs[k], l) {
				if _, ok := allowed[k][f.name]; ok {
					continue
				}
				diff = append(diff, fmt.Sprintf("%s %q: input %q %s is %s upstream, %s in assets/", kind, name, k, f.name, f.up, f.local))
			}
		}
	}
	return diff
}

// load parses one metadata.yml.
func load(path string) (metadata.Plugin, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from a fixed allow-list.
	if err != nil {
		return metadata.Plugin{}, err
	}
	return metadata.Parse(raw, false)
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
// default, min, max and zero.
func diffFields(up, local metadata.Input) []fieldDiff {
	var out []fieldDiff
	add := func(name, u, l string) {
		if u != l {
			out = append(out, fieldDiff{name: name, up: show(u), local: show(l)})
		}
	}
	add("type", up.Type, local.Type)
	add("default", string(up.Default), string(local.Default))
	add("min", bound(up.Min), bound(local.Min))
	add("max", bound(up.Max), bound(local.Max))
	add("zero", up.Zero, local.Zero)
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
