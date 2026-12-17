package guest

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// CardWidth is the width in px of the box a section is laid out in.
const CardWidth = 480

// FallbackFontHeadroom is how much wider than TextWidth measures a
// viewer's fallback font can draw text. Fit text into width /
// FallbackFontHeadroom, or center it with text-anchor="middle".
const FallbackFontHeadroom = 1.14

// TextWidth returns the width in px of text at size px, measured with
// the card's font: bold selects its bold face. In a module it asks the
// host, which measures as the built-in partials do.
func TextWidth(text string, size float64, bold bool) float64 {
	if text == "" || size <= 0 {
		return 0
	}
	return textWidth(text, size, bold)
}

// Wrap greedily word-wraps text into lines no wider than maxWidth at
// size px. Whitespace runs collapse to one space; a word wider than
// maxWidth gets a line of its own.
func Wrap(text string, size, maxWidth float64) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	space := TextWidth(" ", size, false)
	var lines []string
	line, lineWidth := words[0], TextWidth(words[0], size, false)
	for _, word := range words[1:] {
		wordWidth := TextWidth(word, size, false)
		if lineWidth+space+wordWidth <= maxWidth {
			line += " " + word
			lineWidth += space + wordWidth
			continue
		}
		lines = append(lines, line)
		line, lineWidth = word, wordWidth
	}
	return append(lines, line)
}

// EscapeXML escapes text for SVG character data or an attribute value.
func EscapeXML(text string) string {
	return html.EscapeString(text)
}

// TextOptions styles Text.
type TextOptions struct {
	Size   float64
	Fill   string
	Bold   bool
	Anchor string
}

// Text renders one line of text as a <text> element with its baseline
// at (x, baseline). Colors must be literal values: the rasterizer does
// not resolve CSS variables.
func Text(x, baseline float64, text string, opts TextOptions) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="%s" fill="%s"`,
		coordinate(x), coordinate(baseline), fontSize(opts.Size), EscapeXML(opts.Fill))
	if opts.Bold {
		b.WriteString(` font-weight="bold"`)
	}
	if opts.Anchor != "" {
		fmt.Fprintf(&b, ` text-anchor="%s"`, EscapeXML(opts.Anchor))
	}
	b.WriteString(">")
	b.WriteString(EscapeXML(text))
	b.WriteString("</text>")
	return b.String()
}

// coordinate formats an SVG coordinate rounded to a whole pixel.
func coordinate(value float64) string {
	return fmt.Sprintf("%d", int(math.Round(value)))
}

// fontSize formats a font size to two decimals at most, so a
// fractional size renders as TextWidth measured it.
func fontSize(value float64) string {
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}

// markdownSpecials escapes the characters markdown reads as emphasis,
// code, a link or a table cell.
var markdownSpecials = strings.NewReplacer(
	`\`, `&#92;`,
	"`", `&#96;`,
	`*`, `&#42;`,
	`_`, `&#95;`,
	`[`, `&#91;`,
	`]`, `&#93;`,
	`|`, `&#124;`,
)

// leadingSpaces matches the spaces that start a line, which markdown
// reads as an indented code block from four on.
var leadingSpaces = regexp.MustCompile(`(?m)^ +`)

// blockMarker matches what makes a line a heading, list item, setext
// underline or thematic break: one to six #, a -, + or a number of up
// to nine digits followed by . or ) when a space or the line's end
// follows, or a line of - or = alone. A > is already escaped as &gt;.
var blockMarker = regexp.MustCompile(`(?m)^(#{1,6}|[+-]|[0-9]{1,9}[.)])( |$)|^([-=])[-= ]*$`)

// EscapeMarkdown escapes text for markdown or inline HTML, so it
// renders as written: a line that starts as a heading, quote or list
// item would has its marker escaped, and leading spaces are dropped.
func EscapeMarkdown(text string) string {
	escaped := markdownSpecials.Replace(html.EscapeString(text))
	escaped = leadingSpaces.ReplaceAllString(escaped, "")
	return blockMarker.ReplaceAllStringFunc(escaped, func(line string) string {
		marker := blockMarker.FindStringSubmatch(line)
		if marker[3] != "" {
			return "&#" + strconv.Itoa(int(line[0])) + ";" + line[1:]
		}
		last := len(marker[1]) - 1
		return marker[1][:last] + "&#" + strconv.Itoa(int(marker[1][last])) + ";" + marker[2]
	})
}
