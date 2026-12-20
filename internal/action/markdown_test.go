package action

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestRunCLIWith_Markdown_PerPlugin verifies that markdown output in
// per-plugin mode writes the SVGs into output_dir and a markdown file
// named by filename, whose `<img>` paths reach the SVGs from the
// markdown file's directory, and that filename does not force combined
// mode.
func TestRunCLIWith_Markdown_PerPlugin(t *testing.T) {
	workDir := t.TempDir()
	svgDir := filepath.Join(workDir, "metrics-renders")

	args := []string{
		"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "README.md", "--output-dir", svgDir,
		"--plugin", "plugin_header=true",
		// Per-plugin mode does not use markdown_cache, so it is not
		// validated.
		"--plugin", "markdown_cache=../elsewhere",
	}
	err := runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(svgDir, "header.svg")); statErr != nil {
		t.Errorf("header.svg not written: %v", statErr)
	}
	doc, err := os.ReadFile(filepath.Join(workDir, "README.md"))
	if err != nil {
		t.Fatalf("README.md not written: %v", err)
	}
	if !strings.Contains(string(doc), `<img src="metrics-renders/header.svg"`) {
		t.Errorf("README.md does not embed metrics-renders/header.svg:\n%s", doc)
	}
}

// TestRunCLIWith_Markdown_FillsTemplateInPlace verifies that a template
// file can also be the output: its markers are filled and the rest of
// the file kept.
func TestRunCLIWith_Markdown_FillsTemplateInPlace(t *testing.T) {
	workDir := t.TempDir()
	readme := filepath.Join(workDir, "README.md")
	if err := os.WriteFile(readme, []byte("# Me\n\n<!-- github-metrics:header -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "README.md", "--output-dir", filepath.Join(workDir, "metrics-renders"), "--plugin", "plugin_header=true", "--plugin", "markdown=README.md"}
	err := runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	doc, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Me\n\n<!-- github-metrics:header:start -->\n" +
		`<img src="metrics-renders/header.svg" alt="header" width="480">` +
		"\n<!-- github-metrics:header:end -->\n"
	if string(doc) != want {
		t.Errorf("README.md =\n%q\nwant\n%q", doc, want)
	}
}

// TestRunCLIWith_Markdown_CombinedEmbedsCache verifies that combined
// markdown output embeds a plugin without a markdown form as its SVG,
// written to markdown_cache beside the markdown file.
func TestRunCLIWith_Markdown_CombinedEmbedsCache(t *testing.T) {
	workDir := t.TempDir()
	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "profile/README.md", "--plugin", "plugin_header=true", "--plugin", "combined=yes"}
	err := runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	svg, err := os.ReadFile(filepath.Join(workDir, "profile", ".cache", "header.svg"))
	if err != nil || !strings.HasPrefix(string(svg), "<svg") {
		t.Errorf("profile/.cache/header.svg = %.40q, %v; want an SVG", svg, err)
	}
	doc, err := os.ReadFile(filepath.Join(workDir, "profile", "README.md"))
	if err != nil {
		t.Fatalf("profile/README.md not written: %v", err)
	}
	if !strings.Contains(string(doc), `<img src=".cache/header.svg" alt="header" width="480">`) {
		t.Errorf("README.md does not embed .cache/header.svg:\n%s", doc)
	}
}

// TestRunCLIWith_Markdown_CombinedStdout verifies that combined markdown
// on stdout writes the embedded SVGs under the output directory.
func TestRunCLIWith_Markdown_CombinedStdout(t *testing.T) {
	workDir := t.TempDir()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	realStdout := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = realStdout })
	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "-", "--plugin", "plugin_header=true", "--plugin", "markdown_cache=renders"}
	err = runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "renders", "header.svg")); statErr != nil {
		t.Errorf("renders/header.svg not written: %v", statErr)
	}
	os.Stdout = realStdout
	_ = writer.Close()
	stdout, _ := io.ReadAll(reader)
	if !strings.Contains(string(stdout), `<img src="renders/header.svg"`) {
		t.Errorf("stdout does not embed renders/header.svg:\n%s", stdout)
	}
}

// TestRunCLIWith_Markdown_CombinedAbsoluteFilename verifies that the
// embedded SVGs go beside a markdown file named by an absolute path.
func TestRunCLIWith_Markdown_CombinedAbsoluteFilename(t *testing.T) {
	workDir := t.TempDir()
	mdDir := t.TempDir()
	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", filepath.Join(mdDir, "README.md"), "--plugin", "plugin_header=true", "--plugin", "combined=yes"}
	err := runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(mdDir, ".cache", "header.svg")); statErr != nil {
		t.Errorf(".cache/header.svg not written beside README.md: %v", statErr)
	}
}

// TestRunCLIWith_Markdown_CombinedTemplateWithoutMarker verifies that a
// section the markdown template leaves out writes no SVG.
func TestRunCLIWith_Markdown_CombinedTemplateWithoutMarker(t *testing.T) {
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "TEMPLATE.md"), []byte("# Me\n<!-- github-metrics:notable -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "README.md", "--plugin", "plugin_header=true", "--plugin", "combined=yes"}
	err := runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	doc, err := os.ReadFile(filepath.Join(workDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(doc), "# Me\n") || strings.Contains(string(doc), "header.svg") {
		t.Errorf("README.md is not the filled template without header:\n%s", doc)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, ".cache", "header.svg")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".cache/header.svg stat err = %v, want it not written", statErr)
	}
}

// runCombinedMarkdownCLI runs combined markdown output of the header
// plugin into workDir, with extra inputs given as key=value.
func runCombinedMarkdownCLI(t *testing.T, workDir, filename string, extra ...string) error {
	t.Helper()
	base := []string{
		"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", filename,
		"--plugin", "plugin_header=true", "--plugin", "combined=yes",
	}
	args := make([]string, 0, len(base)+2*len(extra))
	args = append(args, base...)
	for _, input := range extra {
		args = append(args, "--plugin", input)
	}
	return runWith(context.Background(), runOptions{
		Args:       args,
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
}

// TestRunCLIWith_Markdown_CombinedCacheSymlink verifies that a
// markdown_cache directory symlinked outside the markdown file's
// directory is refused instead of written through.
func TestRunCLIWith_Markdown_CombinedCacheSymlink(t *testing.T) {
	workDir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(workDir, ".cache")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := runCombinedMarkdownCLI(t, workDir, "README.md"); err == nil {
		t.Error("runWith succeeded, want the symlinked cache refused")
	}
	if _, statErr := os.Stat(filepath.Join(outside, "header.svg")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("header.svg written through the symlink (stat err %v)", statErr)
	}
}

// TestRunCLIWith_Markdown_CombinedCacheInRootSymlink verifies that a
// symlink inside the markdown file's directory, at an SVG path or at
// markdown_cache, is refused, so it cannot point a write at the
// markdown file, and the markdown file is left as it was.
func TestRunCLIWith_Markdown_CombinedCacheInRootSymlink(t *testing.T) {
	for name, setup := range map[string]func(workDir string) error{
		"svg": func(workDir string) error {
			if err := os.Mkdir(filepath.Join(workDir, ".cache"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join("..", "README.md"), filepath.Join(workDir, ".cache", "header.svg"))
		},
		"dir": func(workDir string) error {
			return os.Symlink(".", filepath.Join(workDir, ".cache"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			workDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := setup(workDir); err != nil {
				t.Skipf("symlink: %v", err)
			}
			err := runCombinedMarkdownCLI(t, workDir, "README.md")
			if err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Errorf("err = %v, want the symlink refused", err)
			}
			doc, readErr := os.ReadFile(filepath.Join(workDir, "README.md"))
			if readErr != nil || string(doc) != "old\n" {
				t.Errorf("README.md = %.40q, %v; want it left as it was", doc, readErr)
			}
		})
	}
}

// TestRunCLIWith_Markdown_CombinedMarkdownAliasesSVG verifies that a
// markdown path naming one of the SVGs, through a symlink to it, a
// dangling symlink to where it goes, or a hard link, is refused before
// anything is written.
func TestRunCLIWith_Markdown_CombinedMarkdownAliasesSVG(t *testing.T) {
	const oldSVG = "<svg>old</svg>"
	writeOldSVG := func(workDir string) error {
		if err := os.Mkdir(filepath.Join(workDir, ".cache"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(workDir, ".cache", "header.svg"), []byte(oldSVG), 0o600)
	}
	for name, tc := range map[string]struct {
		setup   func(workDir string) error
		wantSVG string // header.svg afterwards; "" for none
	}{
		"dangling symlink": {
			setup: func(workDir string) error {
				return os.Symlink(filepath.Join(".cache", "header.svg"), filepath.Join(workDir, "README.md"))
			},
		},
		"symlink": {
			setup: func(workDir string) error {
				if err := writeOldSVG(workDir); err != nil {
					return err
				}
				return os.Symlink(filepath.Join(".cache", "header.svg"), filepath.Join(workDir, "README.md"))
			},
			wantSVG: oldSVG,
		},
		"hard link": {
			setup: func(workDir string) error {
				if err := writeOldSVG(workDir); err != nil {
					return err
				}
				return os.Link(filepath.Join(workDir, ".cache", "header.svg"), filepath.Join(workDir, "README.md"))
			},
			wantSVG: oldSVG,
		},
	} {
		t.Run(name, func(t *testing.T) {
			workDir := t.TempDir()
			if err := tc.setup(workDir); err != nil {
				t.Skipf("link: %v", err)
			}
			err := runCombinedMarkdownCLI(t, workDir, "README.md")
			var inputErr *InputError
			if !errors.As(err, &inputErr) || inputErr.Key != "markdown_cache" {
				t.Errorf("err = %v, want InputError on markdown_cache", err)
			}
			svg, readErr := os.ReadFile(filepath.Join(workDir, ".cache", "header.svg"))
			if tc.wantSVG == "" {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Errorf("header.svg = %.40q, %v; want nothing written", svg, readErr)
				}
			} else if readErr != nil || string(svg) != tc.wantSVG {
				t.Errorf("header.svg = %.40q, %v; want it left as it was", svg, readErr)
			}
		})
	}
}

// TestRunCLIWith_Markdown_CombinedCacheURLEscaped verifies that a "#"
// in markdown_cache is escaped in the `<img src>` URL but kept in the
// file path.
func TestRunCLIWith_Markdown_CombinedCacheURLEscaped(t *testing.T) {
	workDir := t.TempDir()
	if err := runCombinedMarkdownCLI(t, workDir, "README.md", "markdown_cache=cache#v1"); err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "cache#v1", "header.svg")); statErr != nil {
		t.Errorf("cache#v1/header.svg not written: %v", statErr)
	}
	doc, err := os.ReadFile(filepath.Join(workDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), `<img src="cache%23v1/header.svg"`) {
		t.Errorf("README.md does not embed cache%%23v1/header.svg:\n%s", doc)
	}
}

// TestRunCLIWith_Markdown_CombinedCacheColon verifies that a ":" in
// the first segment of markdown_cache gets a "./" prefix in the
// `<img src>` URL, so it is not read as a scheme.
func TestRunCLIWith_Markdown_CombinedCacheColon(t *testing.T) {
	workDir := t.TempDir()
	if err := runCombinedMarkdownCLI(t, workDir, "README.md", "markdown_cache=cache:one"); err != nil {
		t.Fatalf("runWith markdown: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "cache:one", "header.svg")); statErr != nil {
		t.Errorf("cache:one/header.svg not written: %v", statErr)
	}
	doc, err := os.ReadFile(filepath.Join(workDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), `<img src="./cache:one/header.svg"`) {
		t.Errorf("README.md does not embed ./cache:one/header.svg:\n%s", doc)
	}
}

// TestRunCLIWith_Markdown_CombinedCacheCollision verifies that an SVG
// path equal to the markdown file is refused before anything is
// written.
func TestRunCLIWith_Markdown_CombinedCacheCollision(t *testing.T) {
	workDir := t.TempDir()
	err := runCombinedMarkdownCLI(t, workDir, "header.svg", "markdown_cache=.")
	var inputErr *InputError
	if !errors.As(err, &inputErr) || inputErr.Key != "markdown_cache" {
		t.Errorf("err = %v, want InputError on markdown_cache", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "header.svg")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("header.svg written (stat err %v), want nothing written", statErr)
	}
}

func TestReadMarkdownCache(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		".cache":         ".cache",
		"renders/":       "renders",
		"./a/../renders": "renders",
		".":              ".",
	} {
		if got, err := readMarkdownCache(map[string]any{"markdown_cache": raw}); err != nil || got != want {
			t.Errorf("readMarkdownCache(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"/tmp/cache", "../cache", "a/../../cache", ".git/refs/heads", "docs/.GIT"} {
		_, err := readMarkdownCache(map[string]any{"markdown_cache": raw})
		var inputErr *InputError
		if !errors.As(err, &inputErr) || inputErr.Key != "markdown_cache" {
			t.Errorf("readMarkdownCache(%q) err = %v, want InputError on markdown_cache", raw, err)
		}
	}
}

func TestMarkdownPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		filename  string
		isDefault bool
		want      string
	}{
		{"github-metrics.md", true, filepath.Join("renders", "github-metrics.md")},
		{"README.md", false, filepath.Join("base", "README.md")},
		{"/abs/README.md", false, "/abs/README.md"},
	} {
		if got := markdownPath(tc.filename, tc.isDefault, "base", "renders"); got != tc.want {
			t.Errorf("markdownPath(%q, %v) = %q, want %q", tc.filename, tc.isDefault, got, tc.want)
		}
	}
}

func TestMarkdownSVGDir(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mdPath, svgDir, want string
	}{
		{"/w/README.md", "/w/metrics-renders/", "metrics-renders/"},
		{"/w/metrics-renders/github-metrics.md", "/w/metrics-renders", ""},
		{"/w/docs/stats.md", "/w/metrics-renders", "../metrics-renders/"},
		{"/w/README.md", "/w/a:b/c", "./a:b/c/"},
	} {
		got, err := markdownSVGDir(tc.mdPath, tc.svgDir)
		if err != nil || got != tc.want {
			t.Errorf("markdownSVGDir(%q, %q) = %q, %v; want %q", tc.mdPath, tc.svgDir, got, err, tc.want)
		}
	}
}

func TestLoadMarkdownTemplate(t *testing.T) {
	t.Parallel()
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "mine.md"), []byte("body"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The default name, absent, renders the default document.
	if got, err := loadMarkdownTemplate(map[string]any{}, workDir); err != nil || got != "" {
		t.Errorf("default absent = %q, %v; want empty, nil", got, err)
	}
	if got, err := loadMarkdownTemplate(map[string]any{"markdown": "mine.md"}, workDir); err != nil || got != "body" {
		t.Errorf("mine.md = %q, %v; want body, nil", got, err)
	}
	for _, name := range []string{"missing.md", "https://example.com/t.md"} {
		var inputErr *InputError
		_, err := loadMarkdownTemplate(map[string]any{"markdown": name}, workDir)
		if err == nil || !errors.As(err, &inputErr) || inputErr.Key != "markdown" {
			t.Errorf("%s: err = %v, want InputError on markdown", name, err)
		}
	}
}

func TestWildcardFilename_Markdown(t *testing.T) {
	t.Parallel()
	got, err := WildcardFilename("github-metrics.*", "markdown")
	if err != nil || got != "github-metrics.md" {
		t.Errorf("WildcardFilename = %q, %v; want github-metrics.md", got, err)
	}
}

// TestRunCLIWith_Markdown_CombinedCacheUnderMarkdownPath verifies that
// a markdown_cache under the markdown file's own path is refused before
// anything is written, so no directory is left where the markdown file
// goes.
func TestRunCLIWith_Markdown_CombinedCacheUnderMarkdownPath(t *testing.T) {
	workDir := t.TempDir()
	err := runCombinedMarkdownCLI(t, workDir, "README.md", "markdown_cache=README.md/cache")
	var inputErr *InputError
	if !errors.As(err, &inputErr) || inputErr.Key != "markdown_cache" {
		t.Fatalf("err = %v, want InputError on markdown_cache", err)
	}
	if _, statErr := os.Lstat(filepath.Join(workDir, "README.md")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("README.md stat err = %v, want nothing written there", statErr)
	}
}

// TestDanglingLinkTarget_LongestChain verifies that a chain of
// maxLinkHops symlinks ending in a missing path, which opening the
// first one would create, reports that path, and a longer chain, which
// opening refuses, does not.
func TestDanglingLinkTarget_LongestChain(t *testing.T) {
	t.Parallel()
	for hops, wantOK := range map[int]bool{maxLinkHops: true, maxLinkHops + 1: false} {
		dir := t.TempDir()
		missing := filepath.Join(dir, "missing")
		next := missing
		for idx := range hops {
			link := filepath.Join(dir, "link"+strconv.Itoa(idx))
			if err := os.Symlink(next, link); err != nil {
				t.Skipf("symlink: %v", err)
			}
			next = link
		}
		got, ok := danglingLinkTarget(next)
		if ok != wantOK || (ok && got != resolvedPath(missing)) {
			t.Errorf("%d hops: danglingLinkTarget = %q, %v; want %v", hops, got, ok, wantOK)
		}
	}
}
