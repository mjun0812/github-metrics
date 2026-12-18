package engine

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"testing"
	"testing/fstest"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// stubTemplate is a minimal templates.Template used to keep the
// dispatcher self-contained: it accepts every (account, format) pair
// and emits a fixed SVG when Run is invoked.
type stubTemplate struct{}

func (stubTemplate) Name() string { return "stub" }
func (stubTemplate) Metadata() *templates.TemplateMetadata {
	return &templates.TemplateMetadata{Formats: []string{"svg"}}
}
func (stubTemplate) FS() fs.FS { return fstest.MapFS{} }
func (stubTemplate) Check(_ map[string]any, _, _ string) error {
	return nil
}

func (stubTemplate) Run(_ context.Context, _ *templates.PartialContext) (string, error) {
	return `<svg id="metrics-end"></svg>`, nil
}

// TestDispatch_SVG_SkipsRenderer confirms the #409 Phase C contract: the
// SVG branch returns the post-decoration SVG verbatim WITHOUT invoking
// the Renderer (the template already wrote a Go-computed height, so no
// browser measurement pass is needed). A FakeRenderer wired to error on
// "svg" would surface that error if it were called; the run staying clean
// proves the renderer is bypassed.
func TestDispatch_SVG_SkipsRenderer(t *testing.T) {
	t.Parallel()

	deps := Deps{
		Logger: slog.Default(),
		Render: &render.FakeRenderer{ErrOnConvert: map[string]error{"svg": errors.New("renderer must not be called for svg")}},
		Now:    time.Now,
	}
	res := &Result{}
	out, mime, err := dispatchOutput(
		context.Background(),
		Request{Format: "svg", Template: "stub"},
		deps,
		stubTemplate{},
		plugins.NewData(),
		&templates.PartialContext{Logger: deps.Logger, Now: time.Now},
		res,
	)
	if err != nil {
		t.Fatalf("dispatchOutput(svg): %v", err)
	}
	if mime != "image/svg+xml" {
		t.Errorf("MIME = %q, want image/svg+xml", mime)
	}
	if !bytes.Contains(out, []byte(`<svg id="metrics-end">`)) {
		t.Errorf("Output should contain the stub template's SVG verbatim; got %q", string(out))
	}
	if len(res.Errors) != 0 {
		t.Errorf("svg path must not touch the Renderer, but got %d error(s): %v", len(res.Errors), res.Errors)
	}
}

// TestDispatch_RendererError_PNG_NilOutput verifies the FR-018
// fallback: when the Renderer returns an error on the PNG branch,
// dispatchOutput records the error in res.Errors and returns
// (nil, "").
func TestDispatch_RendererError_PNG_NilOutput(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("simulated renderer failure")
	deps := Deps{
		Logger: slog.Default(),
		Render: &render.FakeRenderer{ErrOnConvert: map[string]error{"png": sentinel}},
		Now:    time.Now,
	}

	res := &Result{}
	out, mime, err := dispatchOutput(
		context.Background(),
		Request{Format: "png", Template: "stub"},
		deps,
		stubTemplate{},
		plugins.NewData(),
		&templates.PartialContext{Logger: deps.Logger, Now: time.Now},
		res,
	)
	if err != nil {
		t.Fatalf("dispatchOutput should not return a top-level error on Renderer failure: %v", err)
	}
	if out != nil {
		t.Errorf("Output should be nil on PNG Renderer failure, got %d bytes", len(out))
	}
	if mime != "" {
		t.Errorf("MIME should be empty on PNG Renderer failure, got %q", mime)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("expected 1 error in res.Errors, got %d", len(res.Errors))
	}
	if !errors.Is(res.Errors[0], sentinel) {
		t.Errorf("res.Errors[0] = %v, want wrap of sentinel", res.Errors[0])
	}
}

// TestDispatch_UnknownFormat keeps the M2 contract: bogus Format
// surfaces as *UnsupportedFormatError.
func TestDispatch_UnknownFormat(t *testing.T) {
	t.Parallel()
	deps := Deps{Logger: slog.Default(), Now: time.Now}
	_, _, err := dispatchOutput(
		context.Background(),
		Request{Format: "bogus", Template: "stub"},
		deps,
		stubTemplate{},
		plugins.NewData(),
		&templates.PartialContext{Logger: deps.Logger, Now: time.Now},
		&Result{},
	)
	var ufe *xerrors.UnsupportedFormatError
	if !errors.As(err, &ufe) {
		t.Errorf("expected *UnsupportedFormatError, got %T: %v", err, err)
	}
}

// sizedTemplate emits an SVG with root dimensions for padding to grow.
type sizedTemplate struct{ stubTemplate }

func (sizedTemplate) Run(_ context.Context, _ *templates.PartialContext) (string, error) {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="100" viewBox="0 0 480 100"></svg>`, nil
}

// paddingRecorder records the padding spec Resize receives.
type paddingRecorder struct {
	render.FakeRenderer
	padding []string
}

func (r *paddingRecorder) Resize(ctx context.Context, in string, opts render.ResizeOpts) (render.ResizeResult, error) {
	r.padding = opts.Padding
	return r.FakeRenderer.Resize(ctx, in, opts)
}

// config_padding grows the SVG output, leaves it as it is when unset or
// "0", and reaches the renderer for raster output.
func TestDispatch_ConfigPadding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		padding any
		height  string
	}{
		{nil, `height="100"`},
		{"0", `height="100"`},
		{"0, 10 + 50%", `height="160"`},
	} {
		inputs := map[string]any{}
		if tc.padding != nil {
			inputs["config_padding"] = tc.padding
		}
		out, _, err := dispatchOutput(context.Background(),
			Request{Format: "svg", Template: "stub", Inputs: inputs},
			Deps{Logger: slog.Default(), Now: time.Now}, sizedTemplate{}, plugins.NewData(),
			&templates.PartialContext{Logger: slog.Default(), Now: time.Now}, &Result{})
		if err != nil {
			t.Fatalf("padding %v: %v", tc.padding, err)
		}
		if !bytes.Contains(out, []byte(tc.height)) {
			t.Errorf("padding %v: output %q, want %s", tc.padding, out, tc.height)
		}
	}

	rec := &paddingRecorder{}
	out, mime, err := dispatchOutput(context.Background(),
		Request{Format: "png", Template: "stub", Inputs: map[string]any{"config_padding": "0, 10 + 50%"}},
		Deps{Logger: slog.Default(), Render: rec, Now: time.Now}, sizedTemplate{}, plugins.NewData(),
		&templates.PartialContext{Logger: slog.Default(), Now: time.Now}, &Result{})
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/png" || len(out) == 0 {
		t.Errorf("got %q and %d bytes, want PNG output", mime, len(out))
	}
	if len(rec.padding) != 1 || rec.padding[0] != "0, 10 + 50%" {
		t.Errorf("renderer padding = %q, want the config_padding input", rec.padding)
	}
}
