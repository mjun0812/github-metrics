package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

func TestBuild_Modes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		envelope string
		inputs   guest.Inputs
		want     *result
	}{
		"user": {
			envelope: `{"account":"user","user":{"bio":" Hello ","description":"ignored"}}`,
			want:     &result{Mode: modeUser, Title: true, Text: "Hello"},
		},
		"organization": {
			envelope: `{"account":"organization","user":{"description":"We build"}}`,
			want:     &result{Mode: modeOrganization, Title: true, Text: "We build"},
		},
		"repository": {
			envelope: `{"account":"repository","user":{"bio":"ignored"},"repo":{"description":"A tool"}}`,
			inputs:   guest.Inputs{titleInput: "no"},
			want:     &result{Mode: modeRepository, Title: false, Text: "A tool"},
		},
		"empty bio skips": {
			envelope: `{"account":"user","user":{"bio":"  "}}`,
		},
		"no account skips": {
			envelope: `{"account":"user","user":null}`,
		},
	} {
		got, err := introduction{}.Build(json.RawMessage(tc.envelope), tc.inputs)
		if err != nil {
			t.Fatalf("%s: Build: %v", name, err)
		}
		if tc.want == nil {
			if got != nil {
				t.Errorf("%s: Build = %#v, want nil", name, got)
			}
			continue
		}
		if res, ok := got.(result); !ok || res != *tc.want {
			t.Errorf("%s: Build = %#v, want %#v", name, got, *tc.want)
		}
	}
}

func TestRenderSVG(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"mode":"organization","title":true,"text":"<b>bold</b> & more"}`)
	svg, height, err := introduction{}.RenderSVG(raw, nil)
	if err != nil {
		t.Fatalf("RenderSVG: %v", err)
	}
	if !strings.Contains(svg, ">About us</text>") || !strings.Contains(svg, "&lt;b&gt;bold&lt;/b&gt; &amp; more") {
		t.Errorf("RenderSVG markup lacks the title or the escaped text:\n%s", svg)
	}
	untitled, untitledHeight, err := introduction{}.RenderSVG(json.RawMessage(`{"mode":"user","title":false,"text":"hi"}`), nil)
	if err != nil {
		t.Fatalf("RenderSVG untitled: %v", err)
	}
	if strings.Contains(untitled, "About") || untitledHeight >= height {
		t.Errorf("untitled section = %q height %d, want no title and less than %d", untitled, untitledHeight, height)
	}
}

func TestRenderSVG_WrapsLongText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 80)
	raw, err := json.Marshal(result{Mode: modeUser, Title: true, Text: long})
	if err != nil {
		t.Fatal(err)
	}
	svg, height, err := introduction{}.RenderSVG(raw, nil)
	if err != nil {
		t.Fatalf("RenderSVG: %v", err)
	}
	lines := strings.Count(svg, "<text") - 1
	if lines < 3 {
		t.Fatalf("long text rendered as %d lines, want it wrapped", lines)
	}
	if minimum := int(headerPitch + float64(lines)*bodyFont*bodyLineRatio); height < minimum {
		t.Errorf("height = %d, want at least %d for %d lines", height, minimum, lines)
	}
}

func TestRenderMarkdown(t *testing.T) {
	t.Parallel()
	got, err := introduction{}.RenderMarkdown(json.RawMessage(`{"mode":"user","title":true,"text":"I *like* [links]"}`), nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	if want := "### About me\n\nI &#42;like&#42; &#91;links&#93;"; got != want {
		t.Errorf("RenderMarkdown = %q, want %q", got, want)
	}
	untitled, err := introduction{}.RenderMarkdown(json.RawMessage(`{"mode":"repository","title":false,"text":"plain"}`), nil)
	if err != nil || untitled != "plain" {
		t.Errorf("RenderMarkdown untitled = %q, %v; want plain", untitled, err)
	}
}
