package wasm

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func requireModule(t *testing.T) {
	t.Helper()
	if !ResvgAvailable() {
		t.Skip("resvg.wasm not embedded: run `mise run resvg-wasm`")
	}
}

const squareSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="20"><rect width="10" height="20" fill="#00f"/></svg>`

func TestRunResvg_WritesPNG(t *testing.T) {
	requireModule(t)
	out, err := RunResvg(context.Background(), []string{"-", "-c"}, []byte(squareSVG), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if got := img.Bounds(); got.Dx() != 10 || got.Dy() != 20 {
		t.Errorf("bounds = %v, want 10x20", got)
	}
}

// TestRun_Concurrent checks that runs sharing the compiled module do
// not interfere with one another: concurrent runs at different zoom
// levels must each return a PNG of their own size.
func TestRunResvg_Concurrent(t *testing.T) {
	requireModule(t)
	const runs = 4
	var waitGroup sync.WaitGroup
	outputs := make([][]byte, runs)
	errs := make([]error, runs)
	for index := range runs {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			zoom := strconv.Itoa(index + 1)
			outputs[index], errs[index] = RunResvg(context.Background(),
				[]string{"--zoom", zoom, "-", "-c"}, []byte(squareSVG), nil)
		}()
	}
	waitGroup.Wait()
	for index, err := range errs {
		if err != nil {
			t.Errorf("run %d: %v", index, err)
			continue
		}
		img, err := png.Decode(bytes.NewReader(outputs[index]))
		if err != nil {
			t.Errorf("run %d: png.Decode: %v", index, err)
			continue
		}
		zoom := index + 1
		if got := img.Bounds(); got.Dx() != 10*zoom || got.Dy() != 20*zoom {
			t.Errorf("run %d: bounds = %v, want %dx%d", index, got, 10*zoom, 20*zoom)
		}
	}
}

func TestRunResvg_InvalidSVGIsExitError(t *testing.T) {
	requireModule(t)
	_, err := RunResvg(context.Background(), []string{"-", "-c"}, []byte("not an svg"), nil)
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("err = %v, want *ExitError", err)
	}
	if exitErr.Code == 0 || exitErr.Stderr == "" {
		t.Errorf("ExitError = %+v, want a non-zero code and resvg's stderr", exitErr)
	}
}

func TestRunResvg_CanceledContext(t *testing.T) {
	requireModule(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunResvg(ctx, []string{"-", "-c"}, []byte(squareSVG), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// TestNotices_EmbeddedWithModule checks that the license notices of the
// crates in the module (scripts/build-resvg-wasm.sh writes them with
// cargo-about) are embedded with it and cover this resvg version.
func TestResvgNotices_EmbeddedWithModule(t *testing.T) {
	requireModule(t)
	notices, err := wasmFS.ReadFile("resvg/NOTICES.txt")
	if err != nil {
		t.Fatalf("resvg.wasm is embedded without NOTICES.txt: rebuild with `mise run resvg-wasm`: %v", err)
	}
	for _, want := range []string{
		"  - resvg " + ResvgVersion() + "\n",
		"  - tiny-skia ",
		"Permission is hereby granted",
	} {
		if !strings.Contains(string(notices), want) {
			t.Errorf("NOTICES.txt does not contain %q", want)
		}
	}
}
