package action

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// ---------------------------------------------------------------------------
// accountForTemplate
// ---------------------------------------------------------------------------

func TestAccountForTemplate(t *testing.T) {
	t.Parallel()
	for template, want := range map[string]plugins.AccountKind{"repository": plugins.AccountRepository, "classic": plugins.AccountUser} {
		if got := accountForTemplate(template); got != want {
			t.Errorf("accountForTemplate(%s) = %q, want %q", template, got, want)
		}
	}
}

func TestTargetOutputPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	absolute := filepath.Join(dir, "absolute.svg")
	for name, want := range map[string]string{
		"-":                  "-",
		absolute:             absolute,
		"github-metrics.svg": filepath.Join(dir, "github-metrics.svg"),
	} {
		if got := targetOutputPath(&Invocation{OutputFilename: name, OutputDir: dir}); got != want {
			t.Errorf("targetOutputPath(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestWriteOutputFile_Success(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "out.svg")
	content := []byte("<svg>hello</svg>")
	if err := writeOutputFile(path, content); err != nil {
		t.Fatalf("writeOutputFile: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(content) {
		t.Errorf("content = %q, want %q", got, content)
	}
}

func TestStringInput_EmptyFallsBack(t *testing.T) {
	t.Parallel()
	if got := stringInput(map[string]any{"x": ""}, "x", "fallback"); got != "fallback" {
		t.Errorf("empty string = %q, want fallback", got)
	}
}

// ---------------------------------------------------------------------------
// isTruthy
// ---------------------------------------------------------------------------

func TestIsTruthy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input any
		want  bool
	}{
		{"bool true", true, true},
		{"string true", "true", true},
		{"string 1", "1", true},
		{"string YES uppercase", "YES", true},
		{"string false", "false", false},
		{"string empty", "", false},
		{"int 1", 1, true},
		{"int 0", 0, false},
		{"float64 0.0", float64(0.0), false},
		{"other type nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isTruthy(tc.input); got != tc.want {
				t.Errorf("isTruthy(%v) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// pluginFlag.String()
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// InputError.Error()
// ---------------------------------------------------------------------------
