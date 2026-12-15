package guest

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// fake is a Plugin that echoes its input, with an optional markdown
// form.
type fake struct{ fail bool }

func (f fake) Build(envelope json.RawMessage, inputs Inputs) (any, error) {
	if f.fail {
		return nil, errors.New("boom")
	}
	return map[string]any{"envelope": envelope, "title": inputs.Bool("plugin_fake_title", true)}, nil
}

func (fake) RenderSVG(result json.RawMessage, _ Inputs) (string, int, error) {
	return string(result), 10, nil
}

type fakeMarkdown struct{ fake }

func (fakeMarkdown) RenderMarkdown(result json.RawMessage, _ Inputs) (string, error) {
	return "md " + string(result), nil
}

// decodeOutput unmarshals a handler's output.
func decodeOutput(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("output %q is not JSON: %v", raw, err)
	}
	return out
}

// TestHandlers is not parallel: Register sets package state.
func TestHandlers(t *testing.T) {
	Register(fake{})
	built := decodeOutput(t, HandleBuild([]byte(`{"envelope":{"a":1},"inputs":{"plugin_fake_title":"no"}}`)))
	result, ok := built["result"].(map[string]any)
	if !ok || result["title"] != false {
		t.Fatalf("build output = %v", built)
	}

	svg := decodeOutput(t, HandleRenderSVG([]byte(`{"result":{"x":1},"inputs":{}}`)))
	if svg["svg"] != `{"x":1}` || svg["height"] != float64(10) {
		t.Errorf("render_svg output = %v", svg)
	}

	if fallback := decodeOutput(t, HandleRenderMarkdown([]byte(`{"result":1}`))); fallback["fallback"] != true {
		t.Errorf("render_markdown without a MarkdownRenderer = %v, want fallback", fallback)
	}
	Register(fakeMarkdown{})
	if md := decodeOutput(t, HandleRenderMarkdown([]byte(`{"result":1}`))); md["markdown"] != "md 1" {
		t.Errorf("render_markdown = %v", md)
	}

	Register(fake{fail: true})
	if failed := decodeOutput(t, HandleBuild([]byte(`{}`))); failed["error"] != "boom" {
		t.Errorf("failing build output = %v", failed)
	}
	if bad := decodeOutput(t, HandleBuild([]byte(`not json`))); bad["error"] == nil {
		t.Errorf("bad input output = %v, want an error", bad)
	}

	Register(nil)
	if missing := decodeOutput(t, HandleBuild([]byte(`{}`))); missing["error"] != errNotRegistered.Error() {
		t.Errorf("unregistered output = %v", missing)
	}
}

func TestInputs(t *testing.T) {
	t.Parallel()
	in := Inputs{"yes": "Yes", "off": "off", "bool": false, "num": float64(3), "str": "7", "empty": "", "junk": "x"}
	if !in.Bool("yes", false) || in.Bool("off", true) || in.Bool("bool", true) || !in.Bool("missing", true) || !in.Bool("junk", true) {
		t.Error("Bool misread an input")
	}
	if in.String("empty", "d") != "d" || in.String("num", "") != "3" || in.String("yes", "") != "Yes" {
		t.Error("String misread an input")
	}
	if in.Int("num", 0) != 3 || in.Int("str", 0) != 7 || in.Int("junk", 9) != 9 {
		t.Error("Int misread an input")
	}
	odd := Inputs{"fraction": 2.5, "huge": 1e12, "hugestr": "99999999999", "negative": float64(-4)}
	if odd.Int("fraction", 1) != 1 || odd.Int("huge", 1) != 1 || odd.Int("hugestr", 1) != 1 || odd.Int("negative", 1) != -4 {
		t.Error("Int accepted a fraction or an out-of-range value")
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()
	lines := Wrap("aa  bb\tcc dd", 10, TextWidth("aa bb", 10, false))
	if len(lines) != 2 || lines[0] != "aa bb" || lines[1] != "cc dd" {
		t.Fatalf("Wrap = %q", lines)
	}
	if Wrap("   ", 10, 100) != nil {
		t.Error("Wrap of blank text is not nil")
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	got := Text(1.4, 2.6, `a<"b">`, TextOptions{Size: 14, Fill: "#777", Bold: true, Anchor: "middle"})
	want := `<text x="1" y="3" font-size="14" fill="#777" font-weight="bold" text-anchor="middle">a&lt;&#34;b&#34;&gt;</text>`
	if got != want {
		t.Errorf("Text = %s\nwant   %s", got, want)
	}
	if got := Text(0, 0, "x", TextOptions{Size: 13.333}); !strings.Contains(got, `font-size="13.33"`) {
		t.Errorf("Text with a fractional size = %s", got)
	}
	for text, want := range map[string]string{
		"*_[x]|`":            "&#42;&#95;&#91;x&#93;&#124;&#96;",
		"# not a heading":    "&#35; not a heading",
		"a\n> quote\n- item": "a\n&gt; quote\n&#45; item",
		"1. first\n2) next":  "1&#46; first\n2&#41; next",
		"      code":         "code",
		"x - y # z":          "x - y # z",
		"2.34.2":             "2.34.2",
		"#tag":               "#tag",
		"-1":                 "-1",
		"1.":                 "1&#46;",
		"---":                "&#45;--",
		"==":                 "&#61;=",
	} {
		if got := EscapeMarkdown(text); got != want {
			t.Errorf("EscapeMarkdown(%q) = %q, want %q", text, got, want)
		}
	}
}
