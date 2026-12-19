package action

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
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

	args := []string{"--user", "octocat", "--template", "classic", "--output", "markdown", "--filename", "README.md", "--output-dir", svgDir, "--plugin", "plugin_header=true"}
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
