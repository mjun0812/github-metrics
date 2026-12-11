package languages

import (
	"slices"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/privacy"
)

// TestAuthoredBy pins upstream's commit selection: an identifier found
// in the author's name or email, or in the message, case ignored, and
// never a merge.
func TestAuthoredBy(t *testing.T) {
	t.Parallel()
	authoring := []string{"octocat", "mona lisa"}
	parent := []plumbing.Hash{plumbing.NewHash("1111111111111111111111111111111111111111")}
	merge := append([]plumbing.Hash{plumbing.NewHash("2222222222222222222222222222222222222222")}, parent...)
	cases := []struct {
		name    string
		commit  object.Commit
		matched bool
	}{
		{"author name", object.Commit{Author: object.Signature{Name: "Mona Lisa", Email: "ml@example.com"}, ParentHashes: parent}, true},
		{"author email", object.Commit{Author: object.Signature{Name: "Someone", Email: "OctoCat@example.com"}, ParentHashes: parent}, true},
		{"message", object.Commit{Author: object.Signature{Name: "Someone", Email: "s@example.com"}, Message: "fix\n\nCo-authored-by: Octocat <o@example.com>\n"}, true},
		{"root commit", object.Commit{Author: object.Signature{Name: "octocat"}}, true},
		{"other author", object.Commit{Author: object.Signature{Name: "Someone", Email: "s@example.com"}, Message: "fix", ParentHashes: parent}, false},
		{"merge", object.Commit{Author: object.Signature{Name: "octocat"}, ParentHashes: merge}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := authoredBy(&tc.commit, authoring); got != tc.matched {
				t.Errorf("authoredBy = %v, want %v", got, tc.matched)
			}
		})
	}
}

// TestCountAdded pins upstream's measure of added lines: leading
// whitespace stripped, UTF-8 bytes, empty lines skipped, a line of
// whitespace kept as its last character, and a CR before the newline
// not counted.
func TestCountAdded(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		added     string
		wantBytes int64
		wantLines int64
	}{
		{"empty", "", 0, 0},
		{"indented", "\tfoo\n    bar()\n", 8, 2},
		{"empty lines", "a\n\n\nb\n", 2, 2},
		{"no final newline", "a\nbc", 3, 2},
		{"whitespace line", "a\n   \t\n", 2, 2},
		{"multibyte", "  é\n", 2, 1},
		{"crlf", "foo\r\n\r\n", 3, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotBytes, gotLines := countAdded(tc.added)
			if gotBytes != tc.wantBytes || gotLines != tc.wantLines {
				t.Errorf("countAdded(%q) = %d, %d; want %d, %d", tc.added, gotBytes, gotLines, tc.wantBytes, tc.wantLines)
			}
		})
	}
}

// TestAddedLines asserts only inserted lines are returned, not the
// unchanged or deleted ones.
func TestAddedLines(t *testing.T) {
	t.Parallel()
	got := addedLines("keep\ndrop\nkeep too\n", "keep\nnew\nkeep too\nlast")
	if want := "new\nlast"; got != want {
		t.Errorf("addedLines = %q, want %q", got, want)
	}
}

// TestIsBinary asserts a NUL byte within git's sniff window marks a
// file as binary, and one past it does not.
func TestIsBinary(t *testing.T) {
	t.Parallel()
	if !isBinary("abc\x00def") {
		t.Error("NUL in the first bytes: want binary")
	}
	if isBinary("plain text\n") {
		t.Error("plain text: want not binary")
	}
	late := make([]byte, binarySniffSize+1)
	for index := range late {
		late[index] = 'a'
	}
	late[binarySniffSize] = 0
	if isBinary(string(late)) {
		t.Error("NUL past the sniff window: want not binary")
	}
}

// TestIndepthResult_ForJSONOmitsPrivatePartial asserts a private
// repository is left out of Partial under privacy.Omit.
func TestIndepthResult_ForJSONOmitsPrivatePartial(t *testing.T) {
	t.Parallel()
	result := &IndepthResult{Partial: []string{privacy.Alias("42"), "octocat/public"}}
	shown := result.ForJSON(privacy.Omit).(*IndepthResult)
	if want := []string{"octocat/public"}; !slices.Equal(shown.Partial, want) {
		t.Errorf("Partial = %v, want %v", shown.Partial, want)
	}
}
