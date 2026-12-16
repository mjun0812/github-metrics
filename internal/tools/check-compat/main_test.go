package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

func writeMeta(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.yml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCompareSet(t *testing.T) {
	t.Parallel()
	up, local := t.TempDir(), t.TempDir()
	writeMeta(t, up, "demo", `
inputs:
  same:
    type: number
    default: 5
    min: 1
    max: 10
  changed:
    type: number
    default: 5
    min: 1
    max: 10
    zero: disable
  allowed:
    type: boolean
    default: no
  gone:
    type: string
  dropped:
    type: string
  listed:
    type: array
    default:
      - a
      - b
  quoted:
    type: array
    default: [a, b]
  ordered:
    type: array
    default: [a, b]
  unset:
    type: string
    default: ""
`)
	writeMeta(t, local, "demo", `
inputs:
  same:
    type: number
    default: 5
    min: 1.0
    max: 10
  changed:
    type: string
    default: 6
    max: 20
  allowed:
    type: boolean
    default: yes
  extra:
    type: string
  listed:
    type: array
    default: [a, c]
  quoted:
    type: array
    default: '["a","b"]'
  ordered:
    type: array
    default:
      - a
      - b
  unset:
    type: string
    default: null
`)
	removed := map[string]metadata.DroppedInput{"dropped": {Reason: "test"}}
	allowed := map[string]map[string]string{"allowed": {"default": "test"}}

	got := compareSet("plugin", up, local, []string{"demo"}, removed, allowed)
	want := []string{
		`plugin "demo": upstream input "gone" missing from assets/`,
		`plugin "demo": input "changed" type is "number" upstream, "string" in assets/`,
		`plugin "demo": input "changed" default is "5" upstream, "6" in assets/`,
		`plugin "demo": input "changed" min is "1" upstream, unset in assets/`,
		`plugin "demo": input "changed" max is "10" upstream, "20" in assets/`,
		`plugin "demo": input "changed" zero is "disable" upstream, unset in assets/`,
		`plugin "demo": input "listed" default is "sequence [\"a\",\"b\"]" upstream, "sequence [\"a\",\"c\"]" in assets/`,
		`plugin "demo": input "quoted" default is "sequence [\"a\",\"b\"]" upstream, "[\"a\",\"b\"]" in assets/`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("compareSet =\n%q\nwant\n%q", got, want)
	}

	// Without an allow-list (templates) only missing inputs count.
	got = compareSet("template", up, local, []string{"demo"}, nil, nil)
	want = []string{
		`template "demo": upstream input "dropped" missing from assets/`,
		`template "demo": upstream input "gone" missing from assets/`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("compareSet without allow-list =\n%q\nwant\n%q", got, want)
	}
}

func TestCompareSet_MissingFile(t *testing.T) {
	t.Parallel()
	up, local := t.TempDir(), t.TempDir()
	writeMeta(t, local, "demo", "inputs: {}\n")
	got := compareSet("plugin", up, local, []string{"demo"}, nil, nil)
	if len(got) != 1 || !strings.HasPrefix(got[0], `upstream plugin "demo": `) {
		t.Fatalf("compareSet = %q, want one upstream read error", got)
	}
}

func TestCheckLinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeMeta(t, filepath.Join(root, "assets", "plugins"), "demo", "inputs:\n"+
		"  one:\n"+
		"    description: |\n"+
		"      See [`two`](#two), [`token`](core.md#token), [`gone`](core.md#gone),\n"+
		"      [titled](core.md#token \"Token\"), [titled gone](core.md#lost 'Lost'),\n"+
		"      [usage](core.md#usage-notes), [`user`](/source/plugins/core/README.md#user),\n"+
		"      [docs](/docs/plugins/core.md), [up](../../../etc/passwd) and [GitHub](https://github.com).\n")
	files := map[string]string{
		"assets/plugins/demo/metadata_ja.yml": "description: '[anchor](#translated)'\n",
		"docs/plugins/demo.ja.md":             "## Translated\n",
		"docs/plugins/demo.md":                "| <a id=\"two\"></a>`two` |\n",
		"docs/plugins/core.md":                "## Usage notes\n\n| <a id=\"token\"></a>`token` |\n",
		"assets/plugins/demo/README.md": "## ⚙️ Options\n\n" +
			`<a href="#%EF%B8%8F-options">top</a> <a href="metadata.yml">spec</a> ` +
			`<a href="/README.md#plugins">index</a> <a href="/README.md#-plugins">old index</a> ` +
			`<img src="/.github/x.png#gh-dark-mode-only"> <a href="https://example.com">out</a>` +
			`<a href='metadata.yml?plain=1#L1'>plain</a> [plain](metadata.yml?plain=1) ` +
			`<a href="missing.md">double</a> <a href='missing.md'>single</a>` + "\n",
		"README.md": "## Plugins\n",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`assets/plugins/demo/README.md: link "/README.md#-plugins": no anchor "-plugins" in the target`,
		`assets/plugins/demo/README.md: link "/.github/x.png#gh-dark-mode-only": target not found`,
		`assets/plugins/demo/README.md: link "missing.md": target not found`,
		`assets/plugins/demo/README.md: link "missing.md": target not found`,
		`assets/plugins/demo/metadata.yml: link "core.md#gone": no anchor "gone" in the target`,
		`assets/plugins/demo/metadata.yml: link "core.md#lost": no anchor "lost" in the target`,
		`assets/plugins/demo/metadata.yml: link "/source/plugins/core/README.md#user": target not found`,
		`assets/plugins/demo/metadata.yml: link "../../../etc/passwd": target outside the repository`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checkLinks =\n%q\nwant\n%q", got, want)
	}
}
