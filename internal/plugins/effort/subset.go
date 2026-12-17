package effort

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// Code subsets that can be counted toward the size, as Open Hub's
// cost estimator splits code.
const (
	SubsetLogic  = "logic"
	SubsetMarkup = "markup"
	SubsetBuild  = "build"
)

// subsets orders the subsets as plugin_effort_code and the card list
// them.
var subsets = []string{SubsetLogic, SubsetMarkup, SubsetBuild}

// Sections of the card and the markdown, as plugin_effort_sections
// names them.
const (
	SectionTotals       = "totals"
	SectionOwners       = "owners"
	SectionRepositories = "repositories"
)

// sections orders the sections as plugin_effort_sections lists them.
var sections = []string{SectionTotals, SectionOwners, SectionRepositories}

// readList reads the comma-separated list input key, or its default
// when it is empty, lowercased, and returns the entries of known that
// it names, in known's order. An entry not in known is an error.
func readList(in map[string]any, key string, known []string) ([]string, error) {
	values := pluginutil.ReadCSV(in, key)
	if len(values) == 0 {
		values = pluginutil.DefaultCSV(key)
	}
	named := map[string]struct{}{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !slices.Contains(known, value) {
			return nil, fmt.Errorf("%s: unknown value %q, want %s", key, value, strings.Join(known, ", "))
		}
		named[value] = struct{}{}
	}
	out := make([]string, 0, len(named))
	for _, value := range known {
		if _, ok := named[value]; ok {
			out = append(out, value)
		}
	}
	return out, nil
}

// buildLanguages are the linguist languages of build scripts and build
// configuration. Linguist files most of them as programming and the
// XML-based and Gradle ones as data.
var buildLanguages = map[string]struct{}{
	"Ant Build System":  {},
	"BitBake":           {},
	"CMake":             {},
	"Dockerfile":        {},
	"Earthly":           {},
	"Gentoo Ebuild":     {},
	"Gentoo Eclass":     {},
	"Gradle":            {},
	"Gradle Kotlin DSL": {},
	"Just":              {},
	"M4":                {},
	"M4Sugar":           {},
	"Makefile":          {},
	"Maven POM":         {},
	"Meson":             {},
	"Ninja":             {},
	"QMake":             {},
	"Starlark":          {},
}

// subsetOf returns the subset of lang: build for a build language,
// logic for another linguist programming language, markup for a
// linguist markup language, and "" for data and prose, which no subset
// counts.
func subsetOf(lang string) string {
	if _, build := buildLanguages[lang]; build {
		return SubsetBuild
	}
	switch sourcecode.Category(lang) {
	case "programming":
		return SubsetLogic
	case "markup":
		return SubsetMarkup
	}
	return ""
}
