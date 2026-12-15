// Command introduction is the introduction WASM plugin, a port of
// upstream lowlighter/metrics' introduction plugin: it shows the
// account's bio, or the organization's or repository's description.
//
// It is a demonstrator of the WASM plugin interface, not a supported
// plugin: to use it, copy it into your own repository and build it
// there. A link back to github.com/mjun0812/github-metrics is
// appreciated.
//
// Build it with
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o introduction.wasm ./wasm/plugins/introduction
//
// and enable it with plugins_wasm: introduction.wasm and
// plugin_introduction: yes. plugin_introduction_title (default yes)
// shows the section title.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

func init() {
	guest.Register(introduction{}, guest.Description("Shows the account's bio, or the repository's description"))
}

// main is never run: a c-shared module only runs init.
func main() {}

// Modes of the result, as upstream names them.
const (
	modeUser         = "user"
	modeOrganization = "organization"
	modeRepository   = "repository"
)

// titleInput shows or hides the section title.
const titleInput = "plugin_introduction_title"

// Layout, mirroring the built-in section header (internal/templates/
// chrome) and upstream's `.introduction { margin: 0 13px 2px }` 14px
// body text.
const (
	headerTop      = 8.0
	headerBand     = 18.0
	headerPitch    = headerTop + headerBand + 2
	headerFont     = 16.0
	headerFill     = "#0366d6"
	iconInset      = 13.0
	iconSize       = 16.0
	iconGap        = 8.0
	iconFill       = "#959da5"
	baselineRatio  = 0.32
	untitledTop    = 8.0
	bodyInset      = 13.0
	bodyFont       = 14.0
	bodyFill       = "#777777"
	bodyLineRatio  = 1.35
	bodyBottom     = 2.0
	bodyMarginBase = 4.0
)

// smileyIcon is the octicon upstream's title shows.
const smileyIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16"><path fill-rule="evenodd" d="M1.5 8a6.5 6.5 0 1113 0 6.5 6.5 0 01-13 0zM8 0a8 8 0 100 16A8 8 0 008 0zM5 8a1 1 0 100-2 1 1 0 000 2zm7-1a1 1 0 11-2 0 1 1 0 012 0zM5.32 9.636a.75.75 0 011.038.175l.007.009c.103.118.22.222.35.31.264.178.683.37 1.285.37.602 0 1.02-.192 1.285-.371.13-.088.247-.192.35-.31l.007-.008a.75.75 0 111.222.87l-.614-.431c.614.43.614.431.613.431v.001l-.001.002-.002.003-.005.007-.014.019a1.984 1.984 0 01-.184.213c-.16.166-.338.316-.53.445-.63.418-1.37.638-2.127.629-.946 0-1.652-.308-2.126-.63a3.32 3.32 0 01-.715-.657l-.014-.02-.005-.006-.002-.003v-.002h-.001l.613-.432-.614.43a.75.75 0 01.183-1.044h.001z"></path></svg>`

// introduction implements guest.Plugin and guest.MarkdownRenderer.
type introduction struct{}

// envelope is the part of the envelope the plugin reads.
type envelope struct {
	Account string `json:"account"`
	User    *struct {
		Bio         string `json:"bio"`
		Description string `json:"description"`
	} `json:"user"`
	Repo *struct {
		Description string `json:"description"`
	} `json:"repo"`
}

// result is what the plugin publishes, as upstream does.
type result struct {
	Mode  string `json:"mode"`
	Title bool   `json:"title"`
	Text  string `json:"text"`
}

// Build implements guest.Plugin. The repository's description is used
// in repository mode, the organization's description for an
// organization and the user's bio otherwise. Empty text skips the
// plugin.
func (introduction) Build(raw json.RawMessage, inputs guest.Inputs) (any, error) {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("introduction: decode envelope: %w", err)
	}
	res := result{Title: inputs.Bool(titleInput, true)}
	switch {
	case env.Repo != nil:
		res.Mode, res.Text = modeRepository, env.Repo.Description
	case env.Account == modeOrganization && env.User != nil:
		res.Mode, res.Text = modeOrganization, env.User.Description
	case env.User != nil:
		res.Mode, res.Text = modeUser, env.User.Bio
	}
	res.Text = strings.TrimSpace(res.Text)
	if res.Text == "" {
		return nil, nil
	}
	return res, nil
}

// heading is the section title upstream shows for mode.
func heading(mode string) string {
	switch mode {
	case modeUser:
		return "About me"
	case modeOrganization:
		return "About us"
	}
	return "About"
}

// RenderSVG implements guest.Plugin: the optional title row, then the
// text word-wrapped to the card width less the fallback-font headroom.
func (introduction) RenderSVG(raw json.RawMessage, _ guest.Inputs) (string, int, error) {
	var res result
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", 0, fmt.Errorf("introduction: decode result: %w", err)
	}
	var b strings.Builder
	top := untitledTop
	if res.Title {
		iconY := headerTop + (headerBand-iconSize)/2
		fmt.Fprintf(&b, `<g transform="translate(%d,%d)" fill="%s">%s</g>`, int(iconInset), int(iconY), iconFill, smileyIcon)
		textX := iconInset + iconSize + iconGap
		baseline := headerTop + headerBand/2 + headerFont*baselineRatio
		b.WriteString(guest.Text(textX, baseline, heading(res.Mode), guest.TextOptions{Size: headerFont, Fill: headerFill}))
		top = headerPitch
	}
	maxWidth := (guest.CardWidth - 2*bodyInset) / guest.FallbackFontHeadroom
	lineHeight := bodyFont * bodyLineRatio
	lines := guest.Wrap(res.Text, bodyFont, maxWidth)
	for i, line := range lines {
		baseline := top + float64(i)*lineHeight + bodyFont
		b.WriteString(guest.Text(bodyInset, baseline, line, guest.TextOptions{Size: bodyFont, Fill: bodyFill}))
	}
	height := top + float64(len(lines))*lineHeight + bodyBottom + bodyMarginBase
	return b.String(), int(math.Ceil(height)), nil
}

// RenderMarkdown implements guest.MarkdownRenderer: the title as a
// heading, as the built-in markdown sections have, then the text.
func (introduction) RenderMarkdown(raw json.RawMessage, _ guest.Inputs) (string, error) {
	var res result
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("introduction: decode result: %w", err)
	}
	body := guest.EscapeMarkdown(res.Text)
	if !res.Title {
		return body, nil
	}
	return "### " + heading(res.Mode) + "\n\n" + body, nil
}
