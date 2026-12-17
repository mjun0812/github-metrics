package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

// Layout, mirroring the built-in section header (internal/templates/
// chrome) and its 13px side insets.
const (
	headerTop       = 8.0
	headerBand      = 18.0
	headerPitch     = headerTop + headerBand + 4
	headerFont      = 16.0
	headerFill      = "#0366d6"
	iconInset       = 13.0
	iconSize        = 16.0
	iconGap         = 8.0
	iconFill        = "#959da5"
	baselineRatio   = 0.32
	sideInset       = 13.0
	packageInset    = 29.0
	repoFont        = 13.0
	repoFill        = "#24292e"
	repoPitch       = 20.0
	packageFont     = 12.0
	packageFill     = "#777777"
	packagePitch    = 17.0
	columnGap       = 10.0
	sectionBottom   = 6.0
	sectionHeading  = "Packages"
	partialNote     = "deps.dev lookups stopped early: some packages or repositories are missing"
	scorecardSuffix = "/10"
)

// packageIcon is the octicon the built-in sections use for packages.
const packageIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16"><path fill-rule="evenodd" d="M8.878.392a1.75 1.75 0 00-1.756 0l-5.25 3.045A1.75 1.75 0 001 4.951v6.098c0 .624.332 1.2.872 1.514l5.25 3.045a1.75 1.75 0 001.756 0l5.25-3.045c.54-.313.872-.89.872-1.514V4.951c0-.624-.332-1.2-.872-1.514L8.878.392zM7.875 1.69a.25.25 0 01.25 0l4.63 2.685L8 7.133 3.245 4.375l4.63-2.685zM2.5 5.677v5.372c0 .09.047.171.125.216l4.625 2.683V8.432L2.5 5.677zm6.25 8.271l4.625-2.683a.25.25 0 00.125-.216V5.677L8.75 8.432v5.516z"></path></svg>`

// ecosystems spells deps.dev's system names as their communities do.
var ecosystems = map[string]string{
	"GO": "Go", "NPM": "npm", "PYPI": "PyPI", "CARGO": "crates.io",
	"MAVEN": "Maven", "NUGET": "NuGet", "RUBYGEMS": "RubyGems",
}

// ecosystem returns the display name of system.
func ecosystem(system string) string {
	if name, ok := ecosystems[system]; ok {
		return name
	}
	return strings.ToLower(system)
}

// scorecardText is the score shown for repo, or "" when it has none.
func scorecardText(repo repository) string {
	if repo.Scorecard == nil {
		return ""
	}
	return "Scorecard " + strconv.FormatFloat(*repo.Scorecard, 'f', 1, 64) + scorecardSuffix
}

// dependentsText is the dependents column of a package, or "" when
// deps.dev counts none, as it does for every Go module.
func dependentsText(count int) string {
	switch {
	case count <= 0:
		return ""
	case count == 1:
		return "1 dependent"
	}
	return compact(count) + " dependents"
}

// compact spells count with a k or M suffix past a thousand.
func compact(count int) string {
	switch {
	case count >= 1_000_000:
		return strconv.FormatFloat(float64(count)/1_000_000, 'f', 1, 64) + "M"
	case count >= 1_000:
		return strconv.FormatFloat(float64(count)/1_000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(count)
}

// fit shortens text with an ellipsis until it fits maxWidth, measured
// with the fallback-font headroom.
func fit(text string, size float64, bold bool, maxWidth float64) string {
	if guest.TextWidth(text, size, bold)*guest.FallbackFontHeadroom <= maxWidth {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		candidate := string(runes) + "…"
		if guest.TextWidth(candidate, size, bold)*guest.FallbackFontHeadroom <= maxWidth {
			return candidate
		}
	}
	return "…"
}

// row writes a line with left text at leftX and right text anchored at
// the card's right inset, shortening the left text to the room left.
func row(builder *strings.Builder, baseline, leftX float64, left, right string, opts guest.TextOptions) {
	rightEdge := guest.CardWidth - sideInset
	room := rightEdge - leftX
	if right != "" {
		rightOpts := guest.TextOptions{Size: packageFont, Fill: packageFill, Anchor: "end"}
		builder.WriteString(guest.Text(rightEdge, baseline, right, rightOpts))
		room -= guest.TextWidth(right, packageFont, false)*guest.FallbackFontHeadroom + columnGap
	}
	builder.WriteString(guest.Text(leftX, baseline, fit(left, opts.Size, opts.Bold, room), opts))
}

// RenderSVG implements guest.Plugin: the section header, then each
// repository with its scorecard and, under it, its packages.
func (depsdev) RenderSVG(raw json.RawMessage, _ guest.Inputs) (string, int, error) {
	var res result
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", 0, fmt.Errorf("depsdev: decode result: %w", err)
	}
	var builder strings.Builder
	iconY := headerTop + (headerBand-iconSize)/2
	fmt.Fprintf(&builder, `<g transform="translate(%d,%d)" fill="%s">%s</g>`, int(iconInset), int(iconY), iconFill, packageIcon)
	headerBaseline := headerTop + headerBand/2 + headerFont*baselineRatio
	builder.WriteString(guest.Text(iconInset+iconSize+iconGap, headerBaseline, sectionHeading,
		guest.TextOptions{Size: headerFont, Fill: headerFill}))

	top := headerPitch
	for _, repo := range res.Repositories {
		row(&builder, top+repoFont, sideInset, repo.Name, scorecardText(repo),
			guest.TextOptions{Size: repoFont, Fill: repoFill, Bold: true})
		top += repoPitch
		for _, published := range repo.Packages {
			left := ecosystem(published.System) + "  " + published.Name + " " + published.Version
			row(&builder, top+packageFont, packageInset, left, dependentsText(published.Dependents),
				guest.TextOptions{Size: packageFont, Fill: packageFill})
			top += packagePitch
		}
	}
	if res.Partial {
		row(&builder, top+packageFont, sideInset, partialNote, "", guest.TextOptions{Size: packageFont, Fill: packageFill})
		top += packagePitch
	}
	return builder.String(), int(math.Ceil(top + sectionBottom)), nil
}

// RenderMarkdown implements guest.MarkdownRenderer: a heading, then a
// list item per repository with its packages nested under it.
func (depsdev) RenderMarkdown(raw json.RawMessage, _ guest.Inputs) (string, error) {
	var res result
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("depsdev: decode result: %w", err)
	}
	var builder strings.Builder
	builder.WriteString("### " + sectionHeading + "\n")
	for _, repo := range res.Repositories {
		builder.WriteString("\n- **" + guest.EscapeMarkdown(repo.Name) + "**")
		if score := scorecardText(repo); score != "" {
			builder.WriteString(" — " + score)
		}
		for _, published := range repo.Packages {
			fmt.Fprintf(&builder, "\n  - %s `%s` %s", ecosystem(published.System),
				strings.ReplaceAll(published.Name, "`", ""), guest.EscapeMarkdown(published.Version))
			if dependents := dependentsText(published.Dependents); dependents != "" {
				builder.WriteString(" — " + dependents)
			}
		}
	}
	if res.Partial {
		builder.WriteString("\n\n_" + partialNote + "_")
	}
	return builder.String(), nil
}
