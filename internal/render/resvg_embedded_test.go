package render

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/wasm"
)

// requireEmbeddedEnv, when set to 1, turns a missing embedded module
// into a test failure instead of a skip. CI sets it so the rasterizer
// tests cannot pass by skipping.
const requireEmbeddedEnv = "METRICS_REQUIRE_EMBEDDED_RESVG"

// embeddedResvg returns a Resvg that runs the embedded module whatever
// METRICS_RESVG_PATH says, or skips when the module is not embedded.
func embeddedResvg(t *testing.T) *Resvg {
	t.Helper()
	if !wasm.ResvgAvailable() {
		t.Skip("resvg.wasm not embedded: run `mise run resvg-wasm`")
	}
	return &Resvg{opts: ResvgOpts{Logger: slog.Default()}}
}

func TestResvgWasm_EmbeddedWhenRequired(t *testing.T) {
	if os.Getenv(requireEmbeddedEnv) != "1" {
		t.Skipf("%s is not 1", requireEmbeddedEnv)
	}
	if !wasm.ResvgAvailable() {
		t.Fatalf("%s=1 but resvg.wasm is not embedded: run `mise run resvg-wasm` before `go test`", requireEmbeddedEnv)
	}
	if wasm.ResvgVersion() == "" {
		t.Error("resvg.wasm is embedded without its VERSION file")
	}
}

// TestResvgWasm_DrawsGenericFamilies checks that the embedded module
// finds a face for each generic family resvg is given. resvg silently
// skips <text> it has no font for, which would leave the image blank.
func TestResvgWasm_DrawsGenericFamilies(t *testing.T) {
	renderer := embeddedResvg(t)
	for _, family := range []string{"sans-serif", "serif", "monospace"} {
		t.Run(family, func(t *testing.T) {
			svg := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="40">` +
				`<text x="4" y="28" font-size="24" font-family="` + family + `" fill="#000">Metrics 123</text></svg>`
			res, err := renderer.Resize(context.Background(), svg, ResizeOpts{Convert: "png"})
			if err != nil {
				t.Fatalf("Resize: %v", err)
			}
			img, err := png.Decode(bytes.NewReader(res.Body))
			if err != nil {
				t.Fatalf("png.Decode: %v", err)
			}
			if painted := countPainted(img); painted < 100 {
				t.Errorf("%d painted pixels: resvg found no %s font", painted, family)
			}
		})
	}
}

// TestResvgWasm_MatchesBinary renders the golden cards with the
// embedded module and with a resvg binary of the same version, and
// expects identical PNGs. It skips unless a binary is available
// (METRICS_RESVG_PATH or PATH) and reports the embedded version. Both
// must also see the same fonts: the binary loads the system fonts, the
// module loads its embedded Liberation fonts plus, for cards beyond
// ASCII, the same system font directories, so the system needs
// Liberation Sans, Serif and Mono installed (CI copies the embedded
// files into ~/.local/share/fonts) and no font that a card's font stack
// names before its generic family.
func TestResvgWasm_MatchesBinary(t *testing.T) {
	embedded := embeddedResvg(t)
	execPath := os.Getenv(resvgPathEnv)
	if execPath == "" {
		found, err := exec.LookPath("resvg")
		if err != nil {
			t.Skip("no resvg binary to compare with: set METRICS_RESVG_PATH or add resvg to PATH")
		}
		execPath = found
	}
	// #nosec G204 -- the binary under test, from METRICS_RESVG_PATH or PATH.
	versionOut, err := exec.Command(execPath, "--version").Output()
	if err != nil {
		t.Fatalf("%s --version: %v", execPath, err)
	}
	if got, want := strings.TrimSpace(string(versionOut)), wasm.ResvgVersion(); got != want {
		t.Skipf("resvg binary %s is version %s, the embedded module %s: outputs are only comparable for the same version",
			execPath, got, want)
	}
	external, err := NewResvg(ResvgOpts{ExecPath: execPath})
	if err != nil {
		t.Fatalf("NewResvg(%s): %v", execPath, err)
	}

	paths, err := filepath.Glob(filepath.Join("..", "..", "tests", "golden", "*", "*.svg"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no golden SVGs found: %v", err)
	}
	ctx := context.Background()
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), func(t *testing.T) {
			svg, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want, err := external.Resize(ctx, string(svg), ResizeOpts{Convert: "png"})
			if err != nil {
				t.Fatalf("binary: %v", err)
			}
			got, err := embedded.Resize(ctx, string(svg), ResizeOpts{Convert: "png"})
			if err != nil {
				t.Fatalf("embedded: %v", err)
			}
			if bytes.Equal(got.Body, want.Body) {
				return
			}
			gotImg, gotErr := png.Decode(bytes.NewReader(got.Body))
			wantImg, wantErr := png.Decode(bytes.NewReader(want.Body))
			if gotErr != nil || wantErr != nil {
				t.Fatalf("PNGs differ and do not decode: embedded %v, binary %v", gotErr, wantErr)
			}
			t.Errorf("PNGs differ: embedded %v, binary %v, %d pixels differ",
				gotImg.Bounds(), wantImg.Bounds(), countDiffering(gotImg, wantImg))
		})
	}
}

// countPainted counts pixels that are not fully transparent.
func countPainted(img image.Image) int {
	painted := 0
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, alpha := img.At(x, y).RGBA(); alpha != 0 {
				painted++
			}
		}
	}
	return painted
}

// countDiffering counts pixels that differ between two images of the
// same bounds, or returns -1 when the bounds differ.
func countDiffering(first, second image.Image) int {
	if first.Bounds() != second.Bounds() {
		return -1
	}
	differing := 0
	bounds := first.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if first.At(x, y) != second.At(x, y) {
				differing++
			}
		}
	}
	return differing
}

func TestNeedsHostFonts(t *testing.T) {
	cases := map[string]bool{
		`<svg><text>Metrics 123</text></svg>`:      false,
		`<svg><text>名前</text></svg>`:               true,
		`<svg><text>café</text></svg>`:             true,
		`<svg><text>&#x4e2d;</text></svg>`:         true,
		`<svg><text>&#128512;</text></svg>`:        true,
		`<svg><text>a &amp; b &lt; c</text></svg>`: false,
	}
	for svg, want := range cases {
		if got := needsHostFonts(svg); got != want {
			t.Errorf("needsHostFonts(%q) = %v, want %v", svg, got, want)
		}
	}
}

func TestFontDirMounts_HostOnlyWhenNeeded(t *testing.T) {
	if mounts := fontDirMounts(false); len(mounts) != 1 || mounts[0].GuestDir != embeddedFontsDir {
		t.Errorf("fontDirMounts(false) = %+v, want only the embedded fonts", mounts)
	}
	if got, want := len(fontDirMounts(true)), len(systemFontDirs())+1; got != want {
		t.Errorf("len(fontDirMounts(true)) = %d, want %d", got, want)
	}
}
