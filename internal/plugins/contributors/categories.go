package contributors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Category is one plugin_contributors_categories entry with the
// contributors who edited a file matching its globs, in List order.
type Category struct {
	Name   string   `json:"name"`
	Logins []string `json:"logins"`
}

// defaultCategories is the plugin_contributors_categories default from
// metadata.yml.
const defaultCategories = `{
  "📚 Documentation": ["README.md", "docs/**"],
  "💻 Code": ["source/**", "src/**"],
  "#️⃣ Others": ["*"]
}`

type categorySpec struct {
	name  string
	globs []string
}

// cloneFunc clones url into dst and returns the repository.
type cloneFunc func(ctx context.Context, dst, url string) (*gogit.Repository, error)

// cloneHistory makes a bare clone of the default branch with its full
// history: categories read commit trees from the object store, so no
// working tree is written.
func cloneHistory(ctx context.Context, dst, url string) (*gogit.Repository, error) {
	return gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{
		URL:          url,
		SingleBranch: true,
		NoCheckout:   true,
		Tags:         gogit.NoTags,
		Progress:     io.Discard,
	})
}

// parseCategories reads plugin_contributors_categories: a JSON object
// mapping each category to a glob or a list of globs, in the order
// given. A decoded object (from INPUTS JSON or a YAML config) has lost
// that order, so its categories are sorted by name. An unset or empty
// value takes the metadata.yml default.
func parseCategories(v any) ([]categorySpec, error) {
	switch x := v.(type) {
	case nil:
		return parseCategoriesJSON(defaultCategories)
	case string:
		if strings.TrimSpace(x) == "" {
			return parseCategoriesJSON(defaultCategories)
		}
		return parseCategoriesJSON(x)
	case map[string]any:
		names := make([]string, 0, len(x))
		for name := range x {
			names = append(names, name)
		}
		sort.Strings(names)
		out := make([]categorySpec, 0, len(names))
		for _, name := range names {
			out = append(out, categorySpec{name: name, globs: flattenGlobs(x[name])})
		}
		return out, nil
	}
	return nil, fmt.Errorf("plugin_contributors_categories: want a JSON object, got %T", v)
}

func parseCategoriesJSON(s string) ([]categorySpec, error) {
	dec := json.NewDecoder(strings.NewReader(s))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("plugin_contributors_categories: want a JSON object")
	}
	var out []categorySpec
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("plugin_contributors_categories: %w", err)
		}
		name, _ := tok.(string)
		var globs any
		if err := dec.Decode(&globs); err != nil {
			return nil, fmt.Errorf("plugin_contributors_categories: %q: %w", name, err)
		}
		out = append(out, categorySpec{name: name, globs: flattenGlobs(globs)})
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("plugin_contributors_categories: %w", err)
	}
	return out, nil
}

// flattenGlobs reads a glob or a nested list of globs, as upstream's
// [globs].flat(Infinity) does.
func flattenGlobs(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, item := range x {
			out = append(out, flattenGlobs(item)...)
		}
		return out
	case []string:
		return x
	}
	return nil
}

// categorize clones the repository at url and returns, for each
// category, the logins whose commits edited a file matching one of its
// globs. Like upstream, a commit counts for a login when the login
// appears, case-insensitively, in its author "name <email>"; merges are
// skipped; and each file counts towards the first category it matches.
func categorize(ctx context.Context, clone cloneFunc, url string, logins []string, specs []categorySpec) ([]Category, error) {
	tmp, err := os.MkdirTemp("", "metrics-contributors-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	repo, err := clone(ctx, tmp, url)
	if err != nil {
		return nil, fmt.Errorf("clone: %w", err)
	}
	found, err := categoriesByLogin(ctx, repo, logins, specs)
	if err != nil {
		return nil, err
	}
	out := make([]Category, len(specs))
	for i, s := range specs {
		out[i] = Category{Name: s.name, Logins: []string{}}
		for _, login := range logins {
			if found[login][i] {
				out[i].Logins = append(out[i].Logins, login)
			}
		}
	}
	return out, nil
}

// categoriesByLogin walks the history from HEAD once, reading the files
// a commit changed only while one of its authors still lacks a category.
func categoriesByLogin(ctx context.Context, repo *gogit.Repository, logins []string, specs []categorySpec) (map[string]map[int]bool, error) {
	head, err := repo.Head()
	if err != nil {
		return nil, fmt.Errorf("head: %w", err)
	}
	commits, err := repo.Log(&gogit.LogOptions{From: head.Hash()})
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	found := make(map[string]map[int]bool, len(logins))
	for _, login := range logins {
		found[login] = map[int]bool{}
	}
	err = commits.ForEach(func(c *object.Commit) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if c.NumParents() > 1 {
			return nil
		}
		author := strings.ToLower(c.Author.Name + " <" + c.Author.Email + ">")
		var who []string
		for _, login := range logins {
			if len(found[login]) < len(specs) && strings.Contains(author, strings.ToLower(login)) {
				who = append(who, login)
			}
		}
		if len(who) == 0 {
			return nil
		}
		files, ferr := changedFiles(c)
		if ferr != nil {
			return ferr
		}
		for _, f := range files {
			i := categoryOf(f, specs)
			if i < 0 {
				continue
			}
			for _, login := range who {
				found[login][i] = true
			}
		}
		return nil
	})
	return found, err
}

// changedFiles lists the paths a commit added, changed or deleted, or
// every path of a root commit, as git log --name-only shows them.
func changedFiles(c *object.Commit) ([]string, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	if c.NumParents() == 0 {
		var out []string
		w := object.NewTreeWalker(tree, true, nil)
		defer w.Close()
		for {
			name, entry, werr := w.Next()
			if errors.Is(werr, io.EOF) {
				return out, nil
			}
			if werr != nil {
				return nil, werr
			}
			if entry.Mode != filemode.Dir {
				out = append(out, name)
			}
		}
	}
	parent, err := c.Parent(0)
	if err != nil {
		return nil, err
	}
	ptree, err := parent.Tree()
	if err != nil {
		return nil, err
	}
	changes, err := ptree.Diff(tree)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(changes))
	for _, ch := range changes {
		name := ch.To.Name
		if name == "" {
			name = ch.From.Name
		}
		out = append(out, name)
	}
	return out, nil
}

// categoryOf returns the index of the first category with a glob
// matching path, case-insensitively, or -1.
func categoryOf(path string, specs []categorySpec) int {
	p := strings.ToLower(path)
	for i, s := range specs {
		for _, g := range s.globs {
			if ok, _ := doublestar.Match(strings.ToLower(g), p); ok {
				return i
			}
		}
	}
	return -1
}
