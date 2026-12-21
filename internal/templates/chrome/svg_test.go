package chrome

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
)

// TestSVGText_Basic renders a start-anchored body-color line and checks
// the coordinate / style attributes and escaped content.
func TestSVGText_Basic(t *testing.T) {
	t.Parallel()
	got := SVGText(10, 20, "a < b & c", SVGTextOpts{})
	for _, want := range []string{
		`x="10"`, `y="20"`, `font-size="14"`, `fill="#777777"`,
		`>a &lt; b &amp; c</text>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "font-weight") || strings.Contains(got, "text-anchor") {
		t.Errorf("zero-value opts should not emit weight/anchor: %q", got)
	}

	got = SVGText(0, 0, "Hi", SVGTextOpts{
		Size: 20, Weight: fontmetrics.Bold, Fill: "#0366d6", Anchor: "middle",
	})
	for _, want := range []string{
		`font-size="20"`, `fill="#0366d6"`, `font-weight="bold"`, `text-anchor="middle"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("non-default opts: missing %q in %q", want, got)
		}
	}
}

// TestSVGText_Empty returns "".
func TestSVGText_Empty(t *testing.T) {
	t.Parallel()
	if got := SVGText(0, 0, "", SVGTextOpts{}); got != "" {
		t.Errorf("SVGText(\"\") = %q, want \"\"", got)
	}
}

// TestSVGText_Truncates clips a long line to MaxWidth with an ellipsis.
func TestSVGText_Truncates(t *testing.T) {
	t.Parallel()
	got := SVGText(0, 0, "The quick brown fox jumps over the lazy dog", SVGTextOpts{MaxWidth: 40})
	if !strings.Contains(got, ellipsis) {
		t.Errorf("expected ellipsis in truncated output: %q", got)
	}
	if strings.Contains(got, "lazy dog") {
		t.Errorf("tail should have been trimmed: %q", got)
	}
}

// TestTruncateToWidth covers the fits / trims / lone-ellipsis paths.
func TestTruncateToWidth(t *testing.T) {
	t.Parallel()
	const size = 14.0
	full := "Contributed to 42 repositories"

	// Fits: wide budget returns the string verbatim.
	if got := TruncateToWidth(full, size, fontmetrics.Regular, 400); got != full {
		t.Errorf("fits: got %q, want %q", got, full)
	}
	// maxWidth<=0 disables truncation.
	if got := TruncateToWidth(full, size, fontmetrics.Regular, 0); got != full {
		t.Errorf("maxWidth=0: got %q, want %q", got, full)
	}
	// Trims: a tight budget yields an ellipsis-terminated prefix that
	// measures within budget.
	got := TruncateToWidth(full, size, fontmetrics.Regular, 60)
	if !strings.HasSuffix(got, ellipsis) {
		t.Errorf("trimmed output should end with ellipsis: %q", got)
	}
	if w := fontmetrics.Width(got, size); w > 60 {
		t.Errorf("trimmed width %.1f exceeds budget 60 (%q)", w, got)
	}
	if len(got) >= len(full) {
		t.Errorf("trimmed output should be shorter: %q", got)
	}
}

// TestSVGField positions the icon placeholder and returns FieldPitch.
func TestSVGField(t *testing.T) {
	t.Parallel()
	markup, h := SVGField(0, 34, CardWidth/2, ":octicon-clock:", "Joined GitHub 18 years ago")
	if h != FieldPitch {
		t.Errorf("height = %v, want %v", h, FieldPitch)
	}
	// Icon: gray-filled group carrying the placeholder at the left inset
	// (colX 0 + inset 5 + icon margin 8 = 13; row top 34 + (20-16)/2 = 36).
	if !strings.Contains(markup, `<g transform="translate(13,36)" fill="#959da5">:octicon-clock:</g>`) {
		t.Errorf("icon group missing/mispositioned: %q", markup)
	}
	// Text: starts past the icon column (13 + 16 + 8 = 37).
	if !strings.Contains(markup, `<text x="37"`) {
		t.Errorf("label x should be 37: %q", markup)
	}
	if !strings.Contains(markup, "Joined GitHub 18 years ago") {
		t.Errorf("label text missing: %q", markup)
	}
}

// TestSVGCalendarRow emits one positioned rect per day, with the shared
// calendar-grid marker; an empty slice is a no-op.
func TestSVGCalendarRow(t *testing.T) {
	t.Parallel()
	if m, h := SVGCalendarRow(240, 34, CardWidth/2, nil); m != "" || h != 0 {
		t.Errorf("empty days = (%q, %v), want (\"\", 0)", m, h)
	}
	days := []plugins.ContributionDay{
		{Color: "#196127"},
		{}, // no color → empty-cell fill
		{Color: "#40c463"},
	}
	markup, h := SVGCalendarRow(240, 34, CardWidth/2, days)
	if h != FieldPitch {
		t.Errorf("height = %v, want %v", h, FieldPitch)
	}
	if !strings.Contains(markup, `data-block="calendar-grid"`) {
		t.Errorf("calendar-grid marker missing: %q", markup)
	}
	if n := strings.Count(markup, "<rect"); n != 3 {
		t.Errorf("want 3 day cells, got %d: %q", n, markup)
	}
	if !strings.Contains(markup, `fill="#196127"`) || !strings.Contains(markup, `fill="#ebedf0"`) {
		t.Errorf("expected literal + empty-cell fills: %q", markup)
	}
	// First cell starts at the icon column (240 + 5 + 8 = 253); the third
	// is two pitches (15px) further right.
	if !strings.Contains(markup, `x="253"`) || !strings.Contains(markup, `x="283"`) {
		t.Errorf("cell x positions off: %q", markup)
	}
}

// TestSVGAvatar covers the circular (user) and rounded-square (org)
// clips plus the href attribute the image-inline stage rewrites.
func TestSVGAvatar(t *testing.T) {
	t.Parallel()
	circ := SVGAvatar(11, 10, 20, "https://x/a.png?a=1&b=2", "hc", true)
	for _, want := range []string{
		`<clipPath id="hc"><circle cx="21" cy="20" r="10"/></clipPath>`,
		`href="https://x/a.png?a=1&amp;b=2"`,
		`clip-path="url(#hc)"`,
	} {
		if !strings.Contains(circ, want) {
			t.Errorf("circular avatar missing %q: %q", want, circ)
		}
	}
	rect := SVGAvatar(11, 10, 20, "https://x/o.png", "ho", false)
	if !strings.Contains(rect, `<rect x="11" y="10" width="20" height="20" rx="3" ry="3"/>`) {
		t.Errorf("org avatar should clip to a 15%% rounded square: %q", rect)
	}
}

func TestSVGSubHeader(t *testing.T) {
	t.Parallel()
	markup, h := SVGSubHeader(120, 54, 224, "Total stargazers")
	if h != SubHeaderPitch {
		t.Errorf("height = %v, want %v", h, SubHeaderPitch)
	}
	for _, want := range []string{
		`text-anchor="middle"`,
		`fill="#0366d6"`,
		`font-size="14"`,
		`>Total stargazers</text>`,
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("sub-header missing %q: %q", want, markup)
		}
	}
}

func TestSVGVBars(t *testing.T) {
	t.Parallel()
	if m, h := SVGVBars(8, 54, 224, nil); m != "" || h != 0 {
		t.Errorf("empty bars = (%q, %v), want (\"\", 0)", m, h)
	}
	bars := []VBar{
		{Value: "1", Label: "1", Caption: "Apr.", Share: 0.05, Level: 1},
		{Value: "3", Label: "2", Share: 1.0, Level: 4},
	}
	markup, height := SVGVBars(8, 54, 224, bars)
	if !strings.Contains(markup, `data-block="chart-bars"`) {
		t.Errorf("chart-bars marker missing: %q", markup)
	}
	if n := strings.Count(markup, "<rect"); n != 2 {
		t.Errorf("want 2 bars, got %d: %q", n, markup)
	}
	// Literal contribution-graph fills, no CSS var() references.
	if !strings.Contains(markup, `fill="#9be9a8"`) || !strings.Contains(markup, `fill="#216e39"`) {
		t.Errorf("expected literal L1/L4 fills: %q", markup)
	}
	if strings.Contains(markup, "var(") {
		t.Errorf("must not emit CSS var() references: %q", markup)
	}
	// The month caption reserves an extra label line, so a captioned chart
	// is one label-line taller than an uncaptioned one.
	_, hNoCaption := SVGVBars(8, 54, 224, []VBar{{Label: "1", Share: 0.5, Level: 2}})
	if height <= hNoCaption {
		t.Errorf("captioned height %v should exceed uncaptioned %v", height, hNoCaption)
	}
}

// Values wider than a bar's span would run into each other when their
// bars are about as tall, so only every other one of a level run is drawn.
func TestSVGVBars_LeavesOutValuesThatWouldOverlap(t *testing.T) {
	t.Parallel()
	level := make([]VBar, 12)
	for idx := range level {
		level[idx] = VBar{Value: "123.4m", Label: "1", Share: 1, Level: 4}
	}
	markup, _ := SVGVBars(8, 0, 224, level)
	if got := strings.Count(markup, ">123.4m<"); got != 6 {
		t.Errorf("level bars: %d values drawn, want 6", got)
	}

	stepped := make([]VBar, 12)
	for idx := range stepped {
		stepped[idx] = VBar{Value: "123.4m", Label: "1", Share: float64(idx%2) * 0.5, Level: 4}
	}
	markup, _ = SVGVBars(8, 0, 224, stepped)
	if got := strings.Count(markup, ">123.4m<"); got != 12 {
		t.Errorf("bars of alternating heights: %d values drawn, want all 12", got)
	}

	narrow := make([]VBar, 12)
	for idx := range narrow {
		narrow[idx] = VBar{Value: "1.2k", Label: "1", Share: 1, Level: 4}
	}
	markup, _ = SVGVBars(8, 0, 224, narrow)
	if got := strings.Count(markup, ">1.2k<"); got != 12 {
		t.Errorf("values narrower than the span: %d drawn, want all 12", got)
	}
}

// TestSVGVBars_DenseTextStaysOnCard packs enough bars that the outermost
// centers sit within half a caption's width of the card edges, and checks
// the captions are moved inward instead of drawn off the card.
func TestSVGVBars_DenseTextStaysOnCard(t *testing.T) {
	t.Parallel()
	bars := make([]VBar, 1000)
	for idx := range bars {
		bars[idx] = VBar{Label: "30", Share: 0.5, Level: 2}
	}
	bars[0].Caption = "June"
	bars[len(bars)-1].Caption = "June"
	markup, _ := SVGVBars(0, 0, CardWidth, bars)
	half := fontmetrics.Width("June", svgBarLabelFont) * svgBarTextSafety / 2
	got := regexp.MustCompile(`<text x="(\d+)"[^>]*>June</text>`).FindAllStringSubmatch(markup, -1)
	if len(got) != 2 {
		t.Fatalf("want 2 captions, got %d", len(got))
	}
	if want := pos(half); got[0][1] != want {
		t.Errorf("first caption x = %s, want %s", got[0][1], want)
	}
	if want := pos(CardWidth - half); got[1][1] != want {
		t.Errorf("last caption x = %s, want %s", got[1][1], want)
	}
}
