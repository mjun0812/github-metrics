package main

import (
	"testing"

	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// TestGeneratedMarkdown_PassesRumdl lints what the generator renders:
// every plugin page in both locales, the READMEs with their plugins
// gallery, and the WASM plugin guides with a table of sample modules.
func TestGeneratedMarkdown_PassesRumdl(t *testing.T) {
	t.Parallel()
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	files := map[string]string{}
	allSlugs := append(append([]string(nil), adoptedSlugs...), foundationalSlugs...)
	for _, slug := range allSlugs {
		for _, locale := range []localeStrings{enStrings, jaStrings} {
			_, page, _, err := pluginPage(root, slug, locale)
			if err != nil {
				t.Fatalf("plugin %s (%s): %v", slug, locale.Code, err)
			}
			files["docs/plugins/"+slug+locale.FileSuffix+".md"] = page
		}
	}
	for _, name := range readmeNames {
		_, updated, err := renderReadme(root, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = updated
	}
	infos := []wasmplugin.Info{
		{Slug: "offline", Manifest: wasmplugin.Manifest{Description: "Draws a card | with a pipe"}},
		{
			Slug:     "online",
			Manifest: wasmplugin.Manifest{Description: "Fetches data", Hosts: []string{"api.example.com", "example.org"}},
			Markdown: true,
		},
	}
	for _, strs := range wasmTables {
		_, updated, err := renderWASMDoc(root, infos, strs)
		if err != nil {
			t.Fatal(err)
		}
		files[strs.file] = updated
	}
	mdlint.Check(t, mdlint.Docs, files)
}
