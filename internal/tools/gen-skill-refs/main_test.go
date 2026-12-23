package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
)

var expectedPluginSlugs = []string{
	"achievements",
	"activity",
	"base",
	"calendar",
	"contributors",
	"effort",
	"habits",
	"header",
	"isocalendar",
	"languages",
	"notable",
	"people",
	"reactions",
	"releases",
	"repositories",
	"sponsors",
	"sponsorships",
	"stargazers",
	"starlists",
	"stars",
	"topics",
	"traffic",
}

func repoRootForTest(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

func runGenerator(t testing.TB, root string, extraArgs ...string) string {
	t.Helper()
	args := append([]string{"run", "./internal/tools/gen-skill-refs"}, extraArgs...)
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func readGeneratedTree(t testing.TB, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, rel := range []string{"catalog.md", "core-inputs.md"} {
		fullPath := filepath.Join(dir, rel)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", fullPath, err)
		}
		files[rel] = string(raw)
	}
	pluginEntries, err := os.ReadDir(filepath.Join(dir, "plugins"))
	if err != nil {
		t.Fatalf("read %s/plugins: %v", dir, err)
	}
	for _, entry := range pluginEntries {
		if entry.IsDir() {
			t.Fatalf("unexpected subdirectory under plugins/: %s", entry.Name())
		}
		rel := filepath.ToSlash(filepath.Join("plugins", entry.Name()))
		raw, err := os.ReadFile(filepath.Join(dir, "plugins", entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		files[rel] = string(raw)
	}
	return files
}

func collectUnimplementedInputs(t testing.TB, root string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "assets", "plugins", "*", "metadata.yml"))
	if err != nil {
		t.Fatalf("glob metadata.yml: %v", err)
	}
	var unimplemented []string
	for _, match := range matches {
		raw, err := os.ReadFile(match)
		if err != nil {
			t.Fatalf("read %s: %v", match, err)
		}
		parsed, err := metadata.Parse(raw, false)
		if err != nil {
			t.Fatalf("parse %s: %v", match, err)
		}
		for _, key := range parsed.InputOrder {
			if parsed.Inputs[key].Warning == "not implemented" {
				unimplemented = append(unimplemented, key)
			}
		}
	}
	sort.Strings(unimplemented)
	return unimplemented
}

func TestGenSkillRefs_GeneratesAllFilesWithoutUnimplementedInputs(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	outDir := t.TempDir()

	runGenerator(t, root, "-out", outDir)
	generated := readGeneratedTree(t, outDir)

	wantFiles := make([]string, 0, 2+len(expectedPluginSlugs))
	wantFiles = append(wantFiles, "catalog.md", "core-inputs.md")
	for _, slug := range expectedPluginSlugs {
		wantFiles = append(wantFiles, "plugins/"+slug+".md")
	}
	sort.Strings(wantFiles)

	gotFiles := make([]string, 0, len(generated))
	for rel := range generated {
		gotFiles = append(gotFiles, rel)
	}
	sort.Strings(gotFiles)
	if !slices.Equal(gotFiles, wantFiles) {
		t.Fatalf("generated files = %v, want %v", gotFiles, wantFiles)
	}

	unimplemented := collectUnimplementedInputs(t, root)
	if !slices.Contains(unimplemented, "committer_token") || !slices.Contains(unimplemented, "committer_gist") {
		t.Fatalf("expected committer_token and committer_gist in unimplemented list, got %v", unimplemented)
	}
	for _, key := range unimplemented {
		token := "`" + key + "`"
		for rel, content := range generated {
			if strings.Contains(content, token) {
				t.Errorf("%s contains unimplemented input %s", rel, token)
			}
		}
	}
}

func TestGenSkillRefs_MatchesCommittedReferences(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	outDir := t.TempDir()

	runGenerator(t, root, "-out", outDir)
	generated := readGeneratedTree(t, outDir)

	committedDir := filepath.Join(root, "skills", "github-metrics", "references")
	committed := readGeneratedTree(t, committedDir)

	if len(committed) != len(generated) {
		t.Fatalf("committed file count = %d, generated = %d; run `mise run gen-skill-refs`", len(committed), len(generated))
	}
	for rel, wantContent := range generated {
		gotContent, ok := committed[rel]
		if !ok {
			t.Errorf("committed reference missing %s; run `mise run gen-skill-refs`", rel)
			continue
		}
		if gotContent != wantContent {
			t.Errorf("committed %s differs from generated output; run `mise run gen-skill-refs`", rel)
		}
	}
}

func TestGenSkillRefs_Deterministic(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	firstDir := t.TempDir()
	secondDir := t.TempDir()

	runGenerator(t, root, "-out", firstDir)
	runGenerator(t, root, "-out", secondDir)

	firstFiles := readGeneratedTree(t, firstDir)
	secondFiles := readGeneratedTree(t, secondDir)
	if len(firstFiles) != len(secondFiles) {
		t.Fatalf("file counts differ across runs: %d vs %d", len(firstFiles), len(secondFiles))
	}
	for rel, firstContent := range firstFiles {
		if secondFiles[rel] != firstContent {
			t.Errorf("non-deterministic output for %s", rel)
		}
	}
}

func TestGenSkillRefs_ExcludesUnimplementedKeepsImplementedWarnings(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	outDir := t.TempDir()

	runGenerator(t, root, "-out", outDir)
	generated := readGeneratedTree(t, outDir)

	for _, key := range []string{"committer_token", "committer_gist", "config_order", "extras_css"} {
		if strings.Contains(generated["core-inputs.md"], "`"+key+"`") {
			t.Errorf("core-inputs.md should exclude unimplemented input %s", key)
		}
	}

	if !strings.Contains(generated["plugins/notable.md"], "`plugin_notable_limit`") {
		t.Errorf("plugins/notable.md missing implemented input with warning: plugin_notable_limit")
	}
	if !strings.Contains(generated["plugins/notable.md"], "shows 5 unless set") {
		t.Errorf("plugins/notable.md should preserve non-unimplemented warning text for plugin_notable_limit")
	}
	if !strings.Contains(generated["plugins/languages.md"], "`plugin_languages_indepth`") {
		t.Errorf("plugins/languages.md missing implemented input with warning: plugin_languages_indepth")
	}
}

func TestGenSkillRefs_MarkdownPluginsMatchSource(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	outDir := t.TempDir()

	runGenerator(t, root, "-out", outDir)
	generated := readGeneratedTree(t, outDir)

	matches, err := filepath.Glob(filepath.Join(root, "internal", "plugins", "*", "markdown.go"))
	if err != nil {
		t.Fatalf("glob markdown.go: %v", err)
	}
	wantMarkdown := make([]string, 0, len(matches))
	for _, match := range matches {
		wantMarkdown = append(wantMarkdown, filepath.Base(filepath.Dir(match)))
	}
	sort.Strings(wantMarkdown)
	if !slices.Equal(wantMarkdown, []string{"activity", "effort", "notable", "repositories"}) {
		t.Fatalf("unexpected source markdown plugins: %v", wantMarkdown)
	}

	for _, slug := range expectedPluginSlugs {
		page := generated["plugins/"+slug+".md"]
		hasNative := strings.Contains(page, "Markdown output: native Markdown")
		wantNative := slices.Contains(wantMarkdown, slug)
		if hasNative != wantNative {
			t.Errorf("plugins/%s.md native markdown = %t, want %t", slug, hasNative, wantNative)
		}
	}

	catalog := generated["catalog.md"]
	nativeRowPattern := regexp.MustCompile("(?m)^\\|\\s*`([a-z]+)`\\s*\\|[^|]+\\|[^|]+\\|\\s*native\\s*\\|")
	nativeMatches := nativeRowPattern.FindAllStringSubmatch(catalog, -1)
	catalogNative := make([]string, 0, len(nativeMatches))
	for _, match := range nativeMatches {
		catalogNative = append(catalogNative, match[1])
	}
	sort.Strings(catalogNative)
	if !slices.Equal(catalogNative, wantMarkdown) {
		t.Errorf("catalog.md native markdown plugins = %v, want %v", catalogNative, wantMarkdown)
	}
}

func TestGenSkillRefs_PassesRumdl(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	outDir := t.TempDir()

	runGenerator(t, root, "-out", outDir)
	generated := readGeneratedTree(t, outDir)

	files := make(map[string]string, len(generated))
	for rel, content := range generated {
		files["skills/github-metrics/references/"+rel] = content
	}
	mdlint.Check(t, mdlint.Docs, files)
}

func TestSkillMD_FrontmatterLengthAndLinks(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	skillDir := filepath.Join(root, "skills", "github-metrics")
	raw, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	text := string(raw)
	if !strings.HasPrefix(text, "---\n") {
		t.Fatal("SKILL.md must start with YAML frontmatter '---'")
	}
	rest := strings.TrimPrefix(text, "---\n")
	frontmatterRaw, body, found := strings.Cut(rest, "\n---\n")
	if !found {
		t.Fatal("SKILL.md missing closing frontmatter delimiter '---'")
	}

	var frontmatter struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(frontmatterRaw), &frontmatter); err != nil {
		t.Fatalf("parse SKILL.md frontmatter: %v", err)
	}
	if frontmatter.Name != "github-metrics" {
		t.Errorf("frontmatter name = %q, want %q", frontmatter.Name, "github-metrics")
	}
	if strings.TrimSpace(frontmatter.Description) == "" {
		t.Error("frontmatter description must not be empty")
	}
	if descLen := utf8.RuneCountInString(frontmatter.Description); descLen > 1024 {
		t.Errorf("frontmatter description length = %d runes, want <= 1024", descLen)
	}

	bodyLines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(bodyLines) > 500 {
		t.Errorf("SKILL.md body has %d lines, want <= 500", len(bodyLines))
	}

	linkPattern := regexp.MustCompile(`\[[^\]]+\]\(([^)\s]+)\)`)
	inFence := false
	for _, line := range bodyLines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range linkPattern.FindAllStringSubmatch(line, -1) {
			target := match[1]
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
				continue
			}
			pathPart, _, _ := strings.Cut(target, "#")
			cleanPath := filepath.Clean(pathPart)
			if strings.HasPrefix(cleanPath, "..") || filepath.IsAbs(cleanPath) {
				t.Errorf("SKILL.md links outside skill directory: %q", target)
				continue
			}
			fullTarget := filepath.Join(skillDir, cleanPath)
			if _, statErr := os.Stat(fullTarget); statErr != nil {
				t.Errorf("SKILL.md relative reference %q does not exist under skills/github-metrics/", target)
			}
		}
	}
}

func TestWorkflowsMD_CoversRequiredPatterns(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	raw, err := os.ReadFile(filepath.Join(root, "skills", "github-metrics", "references", "workflows.md"))
	if err != nil {
		t.Fatalf("read workflows.md: %v", err)
	}
	content := string(raw)

	requiredSnippets := []struct {
		label   string
		snippet string
	}{
		{"GitHub Actions uses", "mjun0812/github-metrics@"},
		{"GitHub Actions with:", "with:"},
		{"GitHub Actions checkout for config:", "actions/checkout@"},
		{"GitHub Actions config input", "config:"},
		{"Local CLI", "metrics-cli"},
		{"Local CLI install", "gh release download"},
		{"Local CLI token env", "GITHUB_TOKEN"},
		{"Local Docker", "ghcr.io/mjun0812/github-metrics"},
		{"PNG output", "--output png"},
		{"JPEG output", "--output jpeg"},
		{"JSON output CLI", "--output json"},
		{"YAML output CLI", "--output yaml"},
		{"JSON output Action", "config_output: json"},
		{"Per-plugin output_dir", "output_dir:"},
		{"Per-plugin output_action none", "output_action: none"},
		{"Profile README img embed", "<img src="},
		{"Combined mode", "combined:"},
		{"Linked Markdown output", "config_output: markdown"},
		{"Linked Markdown marker", "<!-- github-metrics:"},
		{"Repository template", "template: repository"},
		{"Repository repo input", "repo:"},
	}
	for _, req := range requiredSnippets {
		if !strings.Contains(content, req.snippet) {
			t.Errorf("workflows.md missing %s (%q)", req.label, req.snippet)
		}
	}

	yamlBlockPattern := regexp.MustCompile("(?s)```ya?ml\n(.*?)\n```")
	blocks := yamlBlockPattern.FindAllStringSubmatch(content, -1)
	if len(blocks) < 4 {
		t.Fatalf("workflows.md has only %d YAML code blocks, expected examples for workflows and config", len(blocks))
	}
	for idx, block := range blocks {
		var parsed any
		if err := yaml.Unmarshal([]byte(block[1]), &parsed); err != nil {
			t.Errorf("workflows.md YAML block %d is invalid YAML: %v\n%s", idx+1, err, block[1])
		}
	}
}

func TestMiseTasks_DefinesGenSkillRefs(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	raw, err := os.ReadFile(filepath.Join(root, "mise-tasks", "tasks.toml"))
	if err != nil {
		t.Fatalf("read mise-tasks/tasks.toml: %v", err)
	}
	text := string(raw)
	_, after, found := strings.Cut(text, "[gen-skill-refs]")
	if !found {
		t.Fatal("mise-tasks/tasks.toml missing [gen-skill-refs] task")
	}
	section, _, _ := strings.Cut(after, "\n[")
	if !strings.Contains(section, "description =") {
		t.Error("[gen-skill-refs] task missing description")
	}
	if !strings.Contains(section, "go run ./internal/tools/gen-skill-refs") {
		t.Error("[gen-skill-refs] task does not run `go run ./internal/tools/gen-skill-refs`")
	}
}

func TestLefthook_AgnixAndSkillRefsDrift(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	raw, err := os.ReadFile(filepath.Join(root, "lefthook.yml"))
	if err != nil {
		t.Fatalf("read lefthook.yml: %v", err)
	}

	var config struct {
		PreCommit struct {
			Jobs []struct {
				Name       string   `yaml:"name"`
				Glob       any      `yaml:"glob"`
				Run        string   `yaml:"run"`
				StageFixed bool     `yaml:"stage_fixed"`
				Extra      struct{} `yaml:"-"`
			} `yaml:"jobs"`
		} `yaml:"pre-commit"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatalf("parse lefthook.yml: %v", err)
	}

	toStringSlice := func(value any) []string {
		switch typed := value.(type) {
		case string:
			return []string{typed}
		case []any:
			out := make([]string, 0, len(typed))
			for _, item := range typed {
				if str, ok := item.(string); ok {
					out = append(out, str)
				}
			}
			return out
		default:
			return nil
		}
	}

	var foundAgnix, foundDrift bool
	for _, job := range config.PreCommit.Jobs {
		globs := toStringSlice(job.Glob)
		switch job.Name {
		case "agnix":
			foundAgnix = true
			if !slices.Contains(globs, "skills/**") {
				t.Errorf("lefthook agnix job glob = %v, want to include %q", globs, "skills/**")
			}
		case "skill-refs-drift":
			foundDrift = true
			for _, wantGlob := range []string{
				"assets/plugins/*/metadata.yml",
				"internal/plugins/*/markdown.go",
				"internal/tools/gen-skill-refs/*.go",
			} {
				if !slices.Contains(globs, wantGlob) {
					t.Errorf("skill-refs-drift job glob = %v, missing %q", globs, wantGlob)
				}
			}
			if !strings.Contains(job.Run, "gen-skill-refs") {
				t.Errorf("skill-refs-drift run does not invoke gen-skill-refs: %q", job.Run)
			}
			if !strings.Contains(job.Run, "git add") || !job.StageFixed {
				t.Errorf("skill-refs-drift must re-stage generated files (git add + stage_fixed: true)")
			}
			for _, generatedPath := range []string{
				"skills/github-metrics/references/catalog.md",
				"skills/github-metrics/references/core-inputs.md",
				"skills/github-metrics/references/plugins",
			} {
				if !strings.Contains(job.Run, generatedPath) {
					t.Errorf("skill-refs-drift should target generated path %q specifically", generatedPath)
				}
			}
			if strings.Contains(job.Run, "git add skills/github-metrics/references/") {
				t.Errorf("skill-refs-drift must not stage the entire references/ directory (would pick up manual edits to workflows.md)")
			}
		}
	}
	if !foundAgnix {
		t.Error("lefthook.yml missing agnix pre-commit job")
	}
	if !foundDrift {
		t.Error("lefthook.yml missing skill-refs-drift pre-commit job")
	}
}

func TestReadmes_DocumentAgentSkill(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)
	for _, name := range []string{"README.md", "README_ja.md"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if !strings.Contains(string(raw), "skills/github-metrics") {
			t.Errorf("%s does not mention skills/github-metrics", name)
		}
	}
}

func TestSampleConfig_RendersValidSVG(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)

	// Extract a config YAML example from workflows.md if present, falling back to a sample config only if workflows.md is missing.
	workflowsPath := filepath.Join(root, "skills", "github-metrics", "references", "workflows.md")
	workflowsRaw, err := os.ReadFile(workflowsPath)
	if err != nil {
		t.Fatalf("read workflows.md for sample config: %v", err)
	}
	sampleYAML, err := extractConfigYAMLExample(string(workflowsRaw))
	if err != nil {
		t.Fatalf("extract config YAML example from workflows.md: %v", err)
	}

	configPath := filepath.Join(t.TempDir(), "metrics.yaml")
	if err := os.WriteFile(configPath, []byte(sampleYAML), 0o600); err != nil {
		t.Fatalf("write sample config: %v", err)
	}

	cmd := exec.CommandContext(
		context.Background(),
		"go", "run", "./cmd/metrics-cli",
		"--no-env",
		"--config", configPath,
		"--plugin", "use_mocked_data=true",
		"--dryrun",
		"--filename", "-",
	)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("metrics-cli failed: %v\nstderr:\n%s", err, stderr.String())
	}
	svg := stdout.String()
	if !strings.Contains(svg, "<svg") || !strings.Contains(svg, "</svg>") {
		t.Fatalf("metrics-cli output is not a valid SVG (len=%d)\nstderr:\n%s", len(svg), stderr.String())
	}
}

func TestSampleConfig_RendersStructuredOutputs(t *testing.T) {
	t.Parallel()
	root := repoRootForTest(t)

	workflowsPath := filepath.Join(root, "skills", "github-metrics", "references", "workflows.md")
	workflowsRaw, err := os.ReadFile(workflowsPath)
	if err != nil {
		t.Fatalf("read workflows.md for sample config: %v", err)
	}
	sampleYAML, err := extractConfigYAMLExample(string(workflowsRaw))
	if err != nil {
		t.Fatalf("extract config YAML example from workflows.md: %v", err)
	}

	configPath := filepath.Join(t.TempDir(), "metrics.yaml")
	if err := os.WriteFile(configPath, []byte(sampleYAML), 0o600); err != nil {
		t.Fatalf("write sample config: %v", err)
	}

	for _, format := range []string{"json", "yaml"} {
		cmd := exec.CommandContext(
			context.Background(),
			"go", "run", "./cmd/metrics-cli",
			"--no-env",
			"--config", configPath,
			"--output", format,
			"--plugin", "use_mocked_data=true",
			"--dryrun",
			"--filename", "-",
		)
		cmd.Dir = root
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("metrics-cli --output %s failed: %v\nstderr:\n%s", format, err, stderr.String())
		}

		var payload map[string]any
		switch format {
		case "json":
			if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
				t.Fatalf("metrics-cli --output json produced invalid JSON: %v\noutput:\n%s", err, stdout.String())
			}
		case "yaml":
			if err := yaml.Unmarshal(stdout.Bytes(), &payload); err != nil {
				t.Fatalf("metrics-cli --output yaml produced invalid YAML: %v\noutput:\n%s", err, stdout.String())
			}
		}

		for _, key := range []string{"account", "computed", "config", "errors", "plugins", "user"} {
			if _, ok := payload[key]; !ok {
				t.Errorf("--output %s missing top-level key %q", format, key)
			}
		}
	}
}

func extractConfigYAMLExample(markdown string) (string, error) {
	yamlBlockPattern := regexp.MustCompile("(?s)```ya?ml\n(.*?)\n```")
	for _, match := range yamlBlockPattern.FindAllStringSubmatch(markdown, -1) {
		body := match[1]
		var parsed map[string]any
		if err := yaml.Unmarshal([]byte(body), &parsed); err != nil {
			continue
		}
		if _, hasPlugins := parsed["plugins"]; hasPlugins {
			if _, hasJobs := parsed["jobs"]; !hasJobs {
				return body, nil
			}
		}
	}
	return "", errors.New("no standalone --config YAML block with a top-level plugins: map found in workflows.md")
}
