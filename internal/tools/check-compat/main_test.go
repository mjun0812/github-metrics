package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
`)
	removed := map[string]string{"dropped": "test"}
	allowed := map[string]map[string]string{"allowed": {"default": "test"}}

	got := compareSet("plugin", up, local, []string{"demo"}, removed, allowed)
	want := []string{
		`plugin "demo": upstream input "gone" missing from assets/`,
		`plugin "demo": input "changed" type is "number" upstream, "string" in assets/`,
		`plugin "demo": input "changed" default is "5" upstream, "6" in assets/`,
		`plugin "demo": input "changed" min is "1" upstream, unset in assets/`,
		`plugin "demo": input "changed" max is "10" upstream, "20" in assets/`,
		`plugin "demo": input "changed" zero is "disable" upstream, unset in assets/`,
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
