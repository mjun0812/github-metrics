package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/render"
)

func TestStringSliceInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		inputs map[string]any
		want   []string
	}{
		{"missing key", map[string]any{"other": "x"}, nil},
		{"[]string", map[string]any{"k": []string{"a", "b"}}, []string{"a", "b"}},
		{"single string", map[string]any{"k": "hello"}, []string{"hello"}},
		{"empty string", map[string]any{"k": ""}, nil},
		{"[]any drops non-strings", map[string]any{"k": []any{"p", 42, "r"}}, []string{"p", "r"}},
		{"unsupported type", map[string]any{"k": 12345}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := stringSliceInput(tc.inputs, "k"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("stringSliceInput = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAsBool(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value any
		want  bool
	}{
		{"true bool", true, true},
		{"false bool", false, false},
		{"string true", "true", true},
		{"string 1", "1", true},
		{"string yes", "yes", false},
		{"int", 42, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := asBool(map[string]any{"k": tc.value}, "k"); got != tc.want {
				t.Errorf("asBool(%v) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestOptimizeEnabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		inputs map[string]any
		pass   string
		want   bool
	}{
		{"bool form", map[string]any{"svg.optimize.css": true}, "css", true},
		{"bool form false", map[string]any{"svg.optimize.css": false}, "css", false},
		{"slice form", map[string]any{"optimize": []string{"css", "xml"}}, "xml", true},
		{"slice form other pass", map[string]any{"optimize": []string{"css", "xml"}}, "svg", false},
		{"comma-separated string", map[string]any{"optimize": "css, xml"}, "xml", true},
		{"case-insensitive", map[string]any{"optimize": []string{"CSS"}}, "css", true},
		{"absent", map[string]any{}, "css", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := optimizeEnabled(tc.inputs, tc.pass); got != tc.want {
				t.Errorf("optimizeEnabled(%v, %q) = %v, want %v", tc.inputs, tc.pass, got, tc.want)
			}
		})
	}
}

func TestBuildPipelineStages_WithFetcher(t *testing.T) {
	t.Parallel()

	stages := buildPipelineStages(context.Background(), nil, &fakeImageFetcher{})
	out, errs := render.Apply(stages, `<svg>:octicon-star:<image href="https://example.org/avatar.png"/></svg>`)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if !strings.Contains(out, `class="octicon`) || !strings.Contains(out, `href="data:image/png;base64,AAAA"`) {
		t.Errorf("expected expanded icon and inline image in %s", out)
	}
}

// ---------------------------------------------------------------------------
// repoToMap (tested via MarshalWithProvider with a populated Repo field)
// ---------------------------------------------------------------------------

func TestMarshal_WithRepo_WithPrimaryLanguage(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetRepo(&plugins.Repo{
		Owner:                "org",
		Name:                 "repo",
		PrimaryLanguage:      "Go",
		PrimaryLanguageColor: "#00ADD8",
	})

	body, err := MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	repo := got["repo"].(map[string]any)

	lang, ok := repo["primary_language"].(map[string]any)
	if !ok {
		t.Fatalf("primary_language missing; repo = %v", repo)
	}
	if lang["name"] != "Go" {
		t.Errorf("primary_language.name = %v, want Go", lang["name"])
	}
	if lang["color"] != "#00ADD8" {
		t.Errorf("primary_language.color = %v, want #00ADD8", lang["color"])
	}
}

func TestMarshal_WithRepo_NoPrimaryLanguage(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetRepo(&plugins.Repo{
		Owner: "org",
		Name:  "repo",
		// PrimaryLanguage intentionally empty
	})

	body, err := MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	// The primary_language key must be absent when PrimaryLanguage == "".
	if strings.Contains(string(body), "primary_language") {
		t.Errorf("primary_language should be absent when empty; got: %s", body)
	}
}

// ---------------------------------------------------------------------------
// collectPluginErrors
// ---------------------------------------------------------------------------

func TestCollectPluginErrors(t *testing.T) {
	plugins.RegisterForTest(t, &stubPlugin{name: "sample"})
	pluginErr := errors.New("plugin failure")
	snapshotErr := errors.New("snapshot failure")
	for _, tc := range []struct {
		name     string
		value    any
		snapshot bool
		want     []error
	}{
		{"success", "ok", false, nil},
		{"plugin", pluginErr, false, []error{pluginErr}},
		{"snapshot", "ok", true, []error{snapshotErr}},
		{"both", pluginErr, true, []error{pluginErr, snapshotErr}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := plugins.NewData()
			data.SetPlugin("sample", tc.value)
			if tc.snapshot {
				data.AppendError(snapshotErr)
			}
			got := collectPluginErrors(data)
			if len(got) != len(tc.want) {
				t.Fatalf("errors = %v, want %v", got, tc.want)
			}
			combined := errors.Join(got...)
			for _, cause := range tc.want {
				if !errors.Is(combined, cause) {
					t.Errorf("missing %v in %v", cause, got)
				}
			}
		})
	}
}

// TestDispatch_EmptyFormat_WithTemplate verifies that when Format="" and
// a template is present, the template's first supported format is used.
func TestDispatch_EmptyFormat_WithTemplate(t *testing.T) {
	t.Parallel()

	deps := Deps{Logger: slog.Default(), Render: &render.FakeRenderer{}}
	data := plugins.NewData()

	out, mime, err := dispatchOutput(
		context.Background(),
		Request{Format: ""},
		deps,
		stubTemplate{}, // stubTemplate.Metadata().Formats[0] == "svg"
		data,
		nil,
		&Result{},
	)
	if err != nil {
		t.Fatalf("dispatchOutput(empty format, stub tmpl): %v", err)
	}
	if mime != "image/svg+xml" {
		t.Errorf("MIME = %q, want image/svg+xml (template default)", mime)
	}
	_ = out
}

// TestDispatch_SVG_NoTemplate verifies that requesting "svg" without a
// template returns an InputError.
func TestDispatch_SVG_NoTemplate(t *testing.T) {
	t.Parallel()

	deps := Deps{Logger: slog.Default()}

	_, _, err := dispatchOutput(
		context.Background(),
		Request{Format: "svg"},
		deps,
		nil, // no template
		plugins.NewData(),
		nil,
		&Result{},
	)
	if err == nil {
		t.Fatal("expected error when requesting svg without a template")
	}
}

// ---------------------------------------------------------------------------
// Helpers and stubs
// ---------------------------------------------------------------------------

// stubPlugin is a minimal plugins.Plugin used to register a slot in the
// global registry so plugins.Each visits it during collectPluginErrors tests.
type stubPlugin struct{ name string }

func (s *stubPlugin) Name() string { return s.name }

func (s *stubPlugin) Run(_ context.Context, _ *plugins.PluginContext) (any, error) { return nil, nil }

// fakeImageFetcher is a minimal render.ImageFetcher stub for pipeline stage tests.
type fakeImageFetcher struct{}

func (f *fakeImageFetcher) ImgB64(_ context.Context, _ string) (string, error) {
	return "data:image/png;base64,AAAA", nil
}
