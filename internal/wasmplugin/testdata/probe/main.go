// Command probe is the WASM plugin the wasmplugin tests build. Its
// plugin_probe_mode input picks how it behaves, so one module covers
// the host's success and failure paths.
package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

func init() {
	guest.Register(probe{}, guest.Description("Exercises the WASM plugin host"), guest.Hosts("probe.example.test", "other.example.test"))
}

func main() {}

type probe struct{}

// Build returns the envelope's login and the mode, or fails or skips
// as the mode asks.
func (probe) Build(raw json.RawMessage, inputs guest.Inputs) (any, error) {
	mode := inputs.String("plugin_probe_mode", "ok")
	switch mode {
	case "build-error":
		return nil, errors.New("probe failed")
	case "skip":
		return nil, nil
	case "flood":
		// Refused calls, which still count toward the build's limit.
		answered := 0
		for range 300 {
			if _, err := guest.HTTPGet("https://undeclared.example.test/", ""); err != nil && strings.Contains(err.Error(), "not declared") {
				answered++
			}
		}
		return map[string]any{"mode": mode, "answered": answered}, nil
	case "fetch":
		outcome := fetch(inputs.String("plugin_probe_url", ""))
		outcome["mode"] = mode
		return outcome, nil
	}
	var env struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Config struct {
			Timezone struct {
				Name string `json:"name"`
			} `json:"timezone"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if mode == "timezone" {
		return map[string]any{"mode": mode, "timezone": env.Config.Timezone.Name}, nil
	}
	width := guest.TextWidth("probe", 14, false)
	keys := make([]string, 0, len(inputs))
	for key := range inputs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return map[string]any{"login": env.User.Login, "mode": mode, "width": width, "inputs": keys}, nil
}

// RenderSVG renders the login, or misbehaves as the mode asks.
func (probe) RenderSVG(raw json.RawMessage, inputs guest.Inputs) (string, int, error) {
	var res struct {
		Login string `json:"login"`
		Mode  string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", 0, err
	}
	switch res.Mode {
	case "bad-svg":
		return "<text>unclosed", 20, nil
	case "tall":
		return "<rect/>", 100000, nil
	case "panic":
		panic("probe panic")
	case "markup":
		return inputs.String("plugin_probe_markup", ""), 20, nil
	case "fetch":
		got := fetch("https://probe.example.test/render")
		return guest.Text(5, 15, fmt.Sprint(got["error"]), guest.TextOptions{Size: 14, Fill: "#777777"}), 20, nil
	}
	return guest.Text(5, 15, res.Login, guest.TextOptions{Size: 14, Fill: "#777777"}), 20, nil
}

// RenderMarkdown renders the login, or misbehaves as the mode asks.
func (probe) RenderMarkdown(raw json.RawMessage, _ guest.Inputs) (string, error) {
	var res struct {
		Login string `json:"login"`
		Mode  string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	if res.Mode == "marker" {
		return "<!-- github-metrics:other:end -->", nil
	}
	return fmt.Sprintf("login %s", guest.EscapeMarkdown(res.Login)), nil
}

// fetch requests url, twice, and reports the outcome.
func fetch(url string) map[string]any {
	first, err := guest.HTTPGet(url, "")
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	second, err := guest.HTTPGet(url, "")
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{
		"status": first.Status, "body": string(first.Body), "bodyHex": hex.EncodeToString(first.Body),
		"same": string(first.Body) == string(second.Body),
	}
}
