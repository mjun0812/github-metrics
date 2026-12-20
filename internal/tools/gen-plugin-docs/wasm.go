package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/width"

	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

var (
	wasmMarkerStart = "<!-- AUTOGEN_START: wasm-plugins -->"
	wasmMarkerEnd   = "<!-- AUTOGEN_END: wasm-plugins -->"
	wasmBlockRe     = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(wasmMarkerStart) + `.*?` + regexp.QuoteMeta(wasmMarkerEnd))
)

// wasmTableStrings are the headings and words of the WASM plugin table
// in one locale.
type wasmTableStrings struct {
	file                                   string
	plugin, description, network, markdown string
	none, yes, no                          string
}

var wasmTables = []wasmTableStrings{
	{
		file: "docs/wasm-plugins.md", plugin: "Plugin", description: "Description",
		network: "Network access", markdown: "Markdown", none: "None", yes: "Yes", no: "No (SVG image)",
	},
	{
		file: "docs/wasm-plugins.ja.md", plugin: "プラグイン", description: "説明",
		network: "ネットワークアクセス", markdown: "Markdown", none: "なし", yes: "あり", no: "なし（SVG 画像）",
	},
}

// updateWASMPluginDocs builds every module under wasm/plugins and
// writes the table of what their manifests declare into the WASM plugin
// guides, between the wasm-plugins markers.
func updateWASMPluginDocs(root string) error {
	infos, err := wasmPluginInfos(root)
	if err != nil {
		return err
	}
	for _, strs := range wasmTables {
		raw, updated, err := renderWASMDoc(root, infos, strs)
		if err != nil {
			return err
		}
		if updated == raw {
			continue
		}
		path := filepath.Join(root, strs.file)
		if *check {
			return fmt.Errorf("%s WASM plugin table is stale; run make docs", strs.file)
		}
		if err := os.WriteFile(path, []byte(updated), 0o600); err != nil { //nolint:gosec // operator-controlled docs path
			return fmt.Errorf("write %s: %w", strs.file, err)
		}
	}
	return nil
}

// renderWASMDoc returns the WASM plugin guide strs.file as it is and
// with its table listing infos.
func renderWASMDoc(root string, infos []wasmplugin.Info, strs wasmTableStrings) (raw, updated string, err error) {
	content, err := os.ReadFile(filepath.Join(root, strs.file)) //nolint:gosec // operator-controlled paths inside the project tree
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", strs.file, err)
	}
	if !wasmBlockRe.Match(content) {
		return "", "", fmt.Errorf("%s: markers %s / %s not found", strs.file, wasmMarkerStart, wasmMarkerEnd)
	}
	return string(content), wasmBlockRe.ReplaceAllLiteralString(string(content), renderWASMTable(infos, strs)), nil
}

// wasmPluginInfos builds each wasm/plugins/<slug> module into a
// temporary directory and returns what each declares, ordered by slug.
func wasmPluginInfos(root string) ([]wasmplugin.Info, error) {
	dirs, err := filepath.Glob(filepath.Join(root, "wasm", "plugins", "*", "main.go"))
	if err != nil {
		return nil, err
	}
	out, err := os.MkdirTemp("", "gen-plugin-docs-wasm-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(out) }()
	infos := make([]wasmplugin.Info, 0, len(dirs))
	for _, mainFile := range dirs {
		slug := filepath.Base(filepath.Dir(mainFile))
		target := filepath.Join(out, slug+".wasm")
		build := exec.Command(goTool(), "build", "-trimpath", "-buildmode=c-shared", "-o", target, "./wasm/plugins/"+slug) //nolint:gosec // slug is a directory name in the project tree
		build.Dir = root
		build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
		if output, err := build.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("build wasm plugin %s: %w\n%s", slug, err, output)
		}
		module, err := wasmplugin.Load(context.Background(), target, slog.New(slog.DiscardHandler))
		if err != nil {
			return nil, err
		}
		infos = append(infos, module.Info())
	}
	return infos, nil
}

// renderWASMTable renders the marked block listing infos, its columns
// aligned as oxfmt aligns them, since it formats the guides.
func renderWASMTable(infos []wasmplugin.Info, strs wasmTableStrings) string {
	rows := make([][]string, 0, 1+len(infos))
	rows = append(rows, []string{strs.plugin, strs.description, strs.network, strs.markdown})
	for _, info := range infos {
		network := strs.none
		if len(info.Manifest.Hosts) > 0 {
			hosts := make([]string, len(info.Manifest.Hosts))
			for i, host := range info.Manifest.Hosts {
				hosts[i] = "`" + host + "`"
			}
			network = strings.Join(hosts, ", ")
		}
		markdown := strs.no
		if info.Markdown {
			markdown = strs.yes
		}
		rows = append(rows, []string{
			fmt.Sprintf("[`%s`](../wasm/plugins/%s/main.go)", info.Slug, info.Slug),
			strings.ReplaceAll(info.Manifest.Description, "|", `\|`), network, markdown,
		})
	}
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for column, cell := range row {
			widths[column] = max(widths[column], displayWidth(cell), 3)
		}
	}
	var builder strings.Builder
	builder.WriteString(wasmMarkerStart + "\n\n")
	for index, row := range rows {
		writeTableRow(&builder, row, widths)
		if index == 0 {
			rule := make([]string, len(widths))
			for column, cellWidth := range widths {
				rule[column] = strings.Repeat("-", cellWidth)
			}
			writeTableRow(&builder, rule, widths)
		}
	}
	builder.WriteString("\n" + wasmMarkerEnd)
	return builder.String()
}

// writeTableRow writes one markdown table row, padding each cell to
// its column's width.
func writeTableRow(builder *strings.Builder, row []string, widths []int) {
	for column, cell := range row {
		builder.WriteString("| " + cell + strings.Repeat(" ", widths[column]-displayWidth(cell)) + " ")
	}
	builder.WriteString("|\n")
}

// displayWidth is the columns text takes in a monospaced editor: two
// for an East Asian wide or fullwidth character, one otherwise.
func displayWidth(text string) int {
	columns := 0
	for _, char := range text {
		switch width.LookupRune(char).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			columns += 2
		default:
			columns++
		}
	}
	return columns
}

// goTool is the go command to build modules with: the GO environment
// variable, which make sets to its GO, or go.
func goTool() string {
	if tool := os.Getenv("GO"); tool != "" {
		return tool
	}
	return "go"
}
