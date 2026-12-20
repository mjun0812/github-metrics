package action

import (
	"context"
	"crypto/sha1" //nolint:gosec // git's blob ids are SHA-1
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
)

// treePlan is the commit of Body and Files a branch would get: the
// branch tip, and the tree the commit would hold, or unchanged when the
// tip already holds every file.
type treePlan struct {
	parent    string
	tree      string
	unchanged bool
}

// pendingUpdate is a commit whose ref update got no answer, or a 5xx,
// so GitHub may have applied it, with Filename's URL on the branch.
type pendingUpdate struct {
	commit     string
	metricsURL string
}

// runTreeCommit is the commit path when Files is set: Filename and
// every file of Files land on the branch in one commit.
func (c *Committer) runTreeCommit(ctx context.Context) error {
	var branch string
	if err := c.Policy.Do(ctx, func() error {
		var resolveErr error
		branch, resolveErr = c.resolveBaseBranch(ctx, c.Branch)
		return resolveErr
	}); err != nil {
		return fmt.Errorf("committer: resolve branch: %w", err)
	}
	var result treeCommit
	if err := c.Policy.Do(ctx, func() error {
		var commitErr error
		result, commitErr = c.commitTree(ctx, branch)
		return commitErr
	}); err != nil {
		return fmt.Errorf("committer: commit: %w", err)
	}
	c.Skipped, c.MetricsURL = result.skipped, result.metricsURL
	return nil
}

// treeCommit is the outcome of commitTree: skipped when the branch
// already held every file, else metricsURL is Filename's URL on the
// branch.
type treeCommit struct {
	skipped    bool
	metricsURL string
}

// commitTree commits Body and Files onto branch through the git data
// API: one tree holding every file, one commit on the branch tip, and a
// fast-forward of the branch to it. It reports skipped when the branch
// already holds every file. A branch moved by someone else since its
// tip was read fails the ref update with a retryable error, so a retry
// starts again from the new tip.
//
// basedOn is the tip the first attempt read, and after that the last
// tip a retry checked. A retry on a branch that moved from basedOn to a
// commit not descending from it fails: the branch was rewound or
// rewritten, and committing on its new tip is left to the next run
// (see checkDescends).
//
// A retry on a branch that moved from basedOn fails, as the contents
// API's conflict does, when the commits it moved by changed one of the
// files to content other than Body or Files (see checkConflicts). When
// the branch holds a commit of an earlier attempt whose ref update got
// no answer, the check starts from that commit instead, so a change
// made on top of it, even back to the content at basedOn, is a
// conflict too (see conflictBaseline).
//
// A retry that finds the branch holding every file after earlier ref
// updates got no answer, or a 5xx, reports a commit, not a skip, with
// the URL of the newest of those attempts' commits the branch holds;
// when it holds none, another writer committed the files, and it
// reports a skip (see settlePending).
func (c *Committer) commitTree(ctx context.Context, branch string) (treeCommit, error) {
	parent, err := c.fetchBranchSHA(ctx, branch)
	if err != nil {
		return treeCommit{}, err
	}
	if c.basedOn == "" {
		c.basedOn = parent
	}
	plan, err := c.planTreeAt(ctx, parent)
	if err != nil {
		return treeCommit{}, err
	}
	if plan.unchanged {
		return c.settlePending(ctx, plan.parent)
	}
	if c.refusal != nil && plan.parent == c.refusedAt {
		// The branch has not moved since GitHub refused the update, so
		// the refusal was not a move, such as a protected branch.
		return treeCommit{}, c.refusal
	}
	if plan.parent != c.basedOn {
		if descendErr := c.checkDescends(ctx, c.basedOn, plan.parent); descendErr != nil {
			return treeCommit{}, descendErr
		}
		baseline, baselineErr := c.conflictBaseline(ctx, plan.parent)
		if baselineErr != nil {
			return treeCommit{}, baselineErr
		}
		if conflictErr := c.checkConflicts(ctx, baseline, plan.parent); conflictErr != nil {
			return treeCommit{}, conflictErr
		}
		c.basedOn = plan.parent
	}
	commitSHA, commitURL, err := c.createCommit(ctx, plan)
	if err != nil {
		return treeCommit{}, err
	}
	update := pendingUpdate{commit: commitSHA}
	if prefix, ok := strings.CutSuffix(commitURL, "/commit/"+commitSHA); ok {
		update.metricsURL = prefix + "/blob/" + escapeSegments(branch) + "/" + escapeSegments(c.treePath())
	}
	if err := c.updateRef(ctx, branch, plan.parent, update); err != nil {
		return treeCommit{}, err
	}
	return treeCommit{metricsURL: update.metricsURL}, nil
}

// settlePending is the outcome of an attempt that finds tip holding
// every file: a commit with its URL when tip holds one of the commits
// whose ref update may have been applied, newest first, else a skip,
// as another writer committed the files.
func (c *Committer) settlePending(ctx context.Context, tip string) (treeCommit, error) {
	for idx := len(c.pendingUpdates) - 1; idx >= 0; idx-- {
		applied, err := c.descends(ctx, c.pendingUpdates[idx].commit, tip)
		if err != nil {
			return treeCommit{}, err
		}
		if applied {
			return treeCommit{metricsURL: c.pendingUpdates[idx].metricsURL}, nil
		}
	}
	return treeCommit{skipped: true}, nil
}

// conflictBaseline returns the commit checkConflicts compares tip with:
// the newest of the commits whose ref update may have been applied that
// tip holds, else basedOn. Every such commit descends from basedOn.
func (c *Committer) conflictBaseline(ctx context.Context, tip string) (string, error) {
	for idx := len(c.pendingUpdates) - 1; idx >= 0; idx-- {
		applied, err := c.descends(ctx, c.pendingUpdates[idx].commit, tip)
		if err != nil {
			return "", err
		}
		if applied {
			return c.pendingUpdates[idx].commit, nil
		}
	}
	return c.basedOn, nil
}

// planTree reads branch's tip and plans a commit on it (see planTreeAt).
func (c *Committer) planTree(ctx context.Context, branch string) (treePlan, error) {
	parent, err := c.fetchBranchSHA(ctx, branch)
	if err != nil {
		return treePlan{}, err
	}
	return c.planTreeAt(ctx, parent)
}

// planTreeAt reads each file of Body and Files at commit parent, and
// unless parent holds all of them already, creates the tree that adds
// them to parent's tree. It writes nothing when parent holds them. A
// path where parent holds a directory, or anything else but a regular
// file, fails: the tree would replace it.
func (c *Committer) planTreeAt(ctx context.Context, parent string) (treePlan, error) {
	unchanged := true
	for _, file := range c.treeFiles() {
		entry, err := c.fetchEntry(ctx, file.Path, parent)
		if err != nil {
			return treePlan{}, err
		}
		if entry.kind != "" && entry.kind != "file" {
			return treePlan{}, fmt.Errorf("%s is a %s at %s; not replacing it with a file", file.Path, entry.kind, parent)
		}
		if entry.sha != gitBlobSHA(file.Body) {
			unchanged = false
		}
	}
	if unchanged {
		return treePlan{parent: parent, unchanged: true}, nil
	}
	baseTree, err := c.fetchCommitTree(ctx, parent)
	if err != nil {
		return treePlan{}, err
	}
	tree, err := c.createTree(ctx, baseTree)
	if err != nil {
		return treePlan{}, err
	}
	return treePlan{parent: parent, tree: tree}, nil
}

// gitPath returns the git data API path of the given resource.
func (c *Committer) gitPath(resource string) string {
	return fmt.Sprintf("/repos/%s/%s/git/%s", c.RepoOwner, c.RepoName, resource)
}

// fetchCommitTree returns the tree SHA of commit.
func (c *Committer) fetchCommitTree(ctx context.Context, commit string) (string, error) {
	body, resp, err := c.REST.Get(ctx, c.gitPath("commits/"+commit), nil)
	if err != nil {
		return "", wrapRetryable(err, resp)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		return "", statusError(resp, "fetch commit %s", commit)
	}
	var doc struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", fmt.Errorf("decode commit %s: %w", commit, jerr)
	}
	if doc.Tree.SHA == "" {
		return "", fmt.Errorf("commit %s missing tree.sha", commit)
	}
	return doc.Tree.SHA, nil
}

// treePath is Filename as a git tree path: the trees API refuses "."
// and empty path segments, so "./README.md" becomes "README.md".
func (c *Committer) treePath() string {
	return path.Clean(c.Filename)
}

// statusError is the error of an unexpected status in a git data API
// response: retryable for a 5xx, as a transport error is.
func statusError(resp *http.Response, format string, args ...any) error {
	err := fmt.Errorf(format+": status %d", append(args, statusOf(resp))...)
	if statusOf(resp) >= http.StatusInternalServerError {
		return xerrors.NewRetryableError(err)
	}
	return err
}

// treeEntry is one file of a POST /git/trees request: its content
// inline, or the SHA of a blob holding it.
type treeEntry struct {
	Path    string  `json:"path"`
	Mode    string  `json:"mode"`
	Type    string  `json:"type"`
	Content *string `json:"content,omitempty"`
	SHA     string  `json:"sha,omitempty"`
}

// createTree creates the tree that puts Body at Filename and each of
// Files at its path on top of baseTree, and returns its SHA. A file of
// valid UTF-8 carries its content inline; any other file is first
// stored as a base64 blob, since a JSON string would replace its
// invalid bytes.
func (c *Committer) createTree(ctx context.Context, baseTree string) (string, error) {
	files := c.treeFiles()
	entries := make([]treeEntry, 0, len(files))
	for _, file := range files {
		entry := treeEntry{Path: file.Path, Mode: "100644", Type: "blob"}
		if utf8.Valid(file.Body) {
			content := string(file.Body)
			entry.Content = &content
		} else {
			blobSHA, err := c.createBlob(ctx, file.Body)
			if err != nil {
				return "", err
			}
			entry.SHA = blobSHA
		}
		entries = append(entries, entry)
	}
	payload, err := json.Marshal(map[string]any{"base_tree": baseTree, "tree": entries})
	if err != nil {
		return "", err
	}
	body, resp, err := c.REST.Post(ctx, c.gitPath("trees"), payload, nil)
	if err != nil {
		return "", wrapRetryable(err, resp)
	}
	if resp == nil || resp.StatusCode != http.StatusCreated {
		return "", statusError(resp, "create tree")
	}
	var doc struct {
		SHA string `json:"sha"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", fmt.Errorf("decode tree: %w", jerr)
	}
	if doc.SHA == "" {
		return "", errors.New("created tree missing sha")
	}
	return doc.SHA, nil
}

// createBlob stores content as a blob, sent base64-encoded, and
// returns its SHA.
func (c *Committer) createBlob(ctx context.Context, content []byte) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"content":  base64.StdEncoding.EncodeToString(content),
		"encoding": "base64",
	})
	if err != nil {
		return "", err
	}
	body, resp, err := c.REST.Post(ctx, c.gitPath("blobs"), payload, nil)
	if err != nil {
		return "", wrapRetryable(err, resp)
	}
	if resp == nil || resp.StatusCode != http.StatusCreated {
		return "", statusError(resp, "create blob")
	}
	var doc struct {
		SHA string `json:"sha"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", fmt.Errorf("decode blob: %w", jerr)
	}
	if doc.SHA == "" {
		return "", errors.New("created blob missing sha")
	}
	return doc.SHA, nil
}

// createCommit creates the commit of plan's tree on plan's parent and
// returns its SHA and html_url.
func (c *Committer) createCommit(ctx context.Context, plan treePlan) (string, string, error) {
	author := map[string]string{"name": c.Author.Name, "email": c.Author.Email}
	payload, err := json.Marshal(map[string]any{
		"message":   c.Message,
		"tree":      plan.tree,
		"parents":   []string{plan.parent},
		"author":    author,
		"committer": author,
	})
	if err != nil {
		return "", "", err
	}
	body, resp, err := c.REST.Post(ctx, c.gitPath("commits"), payload, nil)
	if err != nil {
		return "", "", wrapRetryable(err, resp)
	}
	if resp == nil || resp.StatusCode != http.StatusCreated {
		return "", "", statusError(resp, "create commit")
	}
	var doc struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", "", fmt.Errorf("decode commit: %w", jerr)
	}
	if doc.SHA == "" {
		return "", "", errors.New("created commit missing sha")
	}
	return doc.SHA, doc.HTMLURL, nil
}

// updateRef moves branch from parent to commit with GraphQL's
// updateRefs, which GitHub applies only while the branch still points at
// parent, and only as a fast-forward. A branch moved meanwhile, even
// rewound to an ancestor of parent, refuses the update instead of
// taking the commit.
//
// A refusal is retryable: a retry reads the new tip, and fails for good
// when the branch has not moved (see commitTree). A rate limit is
// retryable too, and a retry on the same tip sends the update again.
// Without an answer, or with a 5xx, GitHub may have applied the update,
// so update joins pendingUpdates and the error is retryable. Any other
// HTTP status fails at once.
func (c *Committer) updateRef(ctx context.Context, branch, parent string, update pendingUpdate) error {
	if c.GraphQL == nil {
		return errors.New("update branch: no GraphQL client")
	}
	if c.repositoryID == "" {
		repositoryID, err := c.fetchRepositoryID(ctx)
		if err != nil {
			return err
		}
		c.repositoryID = repositoryID
	}
	err := c.GraphQL.UpdateRef(ctx, c.repositoryID, "refs/heads/"+branch, parent, update.commit)
	if err == nil {
		return nil
	}
	wrapped := fmt.Errorf("update branch %q from %s: %w", branch, parent, err)
	var refUpdateErr *githubapi.RefUpdateError
	switch {
	case errors.As(err, &refUpdateErr) && refUpdateErr.RateLimited:
	case errors.As(err, &refUpdateErr) && refUpdateErr.Refused:
		c.refusedAt, c.refusal = parent, wrapped
	case errors.As(err, &refUpdateErr) && refUpdateErr.Status != 0 && refUpdateErr.Status < http.StatusInternalServerError:
		return wrapped
	default:
		c.pendingUpdates = append(c.pendingUpdates, update)
	}
	return xerrors.NewRetryableError(wrapped)
}

// fetchRepositoryID returns the repository's GraphQL node ID.
func (c *Committer) fetchRepositoryID(ctx context.Context) (string, error) {
	body, resp, err := c.REST.Get(ctx, fmt.Sprintf("/repos/%s/%s", c.RepoOwner, c.RepoName), nil)
	if err != nil {
		return "", wrapRetryable(err, resp)
	}
	if statusOf(resp) != http.StatusOK {
		return "", statusError(resp, "fetch repository %s/%s", c.RepoOwner, c.RepoName)
	}
	var doc struct {
		NodeID string `json:"node_id"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", fmt.Errorf("decode repository: %w", jerr)
	}
	if doc.NodeID == "" {
		return "", errors.New("repository missing node_id")
	}
	return doc.NodeID, nil
}

// treeFiles returns the files a tree commit writes: Body at Filename,
// then Files, with their tree paths.
func (c *Committer) treeFiles() []CommitFile {
	files := make([]CommitFile, 0, len(c.Files)+1)
	files = append(files, CommitFile{Path: c.treePath(), Body: c.Body})
	return append(files, c.Files...)
}

// checkConflicts reports an error naming each file another writer
// changed between the commits basedOn and tip: one whose blob at tip
// differs from its blob at basedOn and from the content this commit
// writes. A file at tip equal to that content, such as after a ref
// update whose answer was lost, is no conflict.
func (c *Committer) checkConflicts(ctx context.Context, basedOn, tip string) error {
	var conflicts []string
	for _, file := range c.treeFiles() {
		before, err := c.fetchBlobSHA(ctx, file.Path, basedOn)
		if err != nil {
			return err
		}
		after, err := c.fetchBlobSHA(ctx, file.Path, tip)
		if err != nil {
			return err
		}
		if after != before && after != gitBlobSHA(file.Body) {
			conflicts = append(conflicts, file.Path)
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("branch moved from %s to %s with other changes to %s; not overwriting them",
			basedOn, tip, strings.Join(conflicts, ", "))
	}
	return nil
}

// fetchBlobSHA returns the blob SHA of filePath at commit, or "" when
// the commit has no file there.
func (c *Committer) fetchBlobSHA(ctx context.Context, filePath, commit string) (string, error) {
	entry, err := c.fetchEntry(ctx, filePath, commit)
	if err != nil || entry.kind != "file" {
		return "", err
	}
	return entry.sha, nil
}

// treeEntryAt is what a commit holds at a path: kind is "file" for a
// regular file, "dir", "symlink" or "submodule", "" when the path is
// missing, and sha the object's SHA.
type treeEntryAt struct {
	kind string
	sha  string
}

// fetchEntry returns what commit holds at filePath, from the git tree
// of filePath's directory, which gives each entry's mode: the contents
// API answers for a symlink to a file as for the file. A directory
// missing at commit, or a path through a file, holds nothing.
func (c *Committer) fetchEntry(ctx context.Context, filePath, commit string) (treeEntryAt, error) {
	dir, name := path.Split(filePath)
	treeish := commit
	if dir = strings.TrimSuffix(dir, "/"); dir != "" {
		treeish += ":" + dir
	}
	body, resp, err := c.REST.Get(ctx, c.gitPath("trees/"+escapeSegments(treeish)), nil)
	if err != nil {
		return treeEntryAt{}, wrapRetryable(err, resp)
	}
	if status := statusOf(resp); status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return treeEntryAt{}, nil
	}
	if statusOf(resp) != http.StatusOK {
		return treeEntryAt{}, statusError(resp, "fetch %s at %s", filePath, commit)
	}
	var doc struct {
		Tree []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return treeEntryAt{}, fmt.Errorf("decode tree of %s at %s: %w", filePath, commit, jerr)
	}
	for _, entry := range doc.Tree {
		if entry.Path != name {
			continue
		}
		switch {
		case entry.Type == "tree":
			return treeEntryAt{kind: "dir", sha: entry.SHA}, nil
		case entry.Type == "commit":
			return treeEntryAt{kind: "submodule", sha: entry.SHA}, nil
		case entry.Mode == "120000":
			return treeEntryAt{kind: "symlink", sha: entry.SHA}, nil
		default:
			return treeEntryAt{kind: "file", sha: entry.SHA}, nil
		}
	}
	if doc.Truncated {
		return treeEntryAt{}, fmt.Errorf("tree of %s at %s is truncated; %s not found in it", filePath, commit, name)
	}
	return treeEntryAt{}, nil
}

// gitBlobSHA returns git's blob id of content.
func gitBlobSHA(content []byte) string {
	hash := sha1.New() //nolint:gosec // git's blob ids are SHA-1
	hash.Write([]byte("blob " + strconv.Itoa(len(content)) + "\x00"))
	hash.Write(content)
	return hex.EncodeToString(hash.Sum(nil))
}

// checkDescends reports an error unless tip descends from basedOn.
func (c *Committer) checkDescends(ctx context.Context, basedOn, tip string) error {
	status, err := c.compareStatus(ctx, basedOn, tip)
	if err != nil {
		return err
	}
	if status != "ahead" && status != "identical" {
		return fmt.Errorf("branch moved from %s to %s, which does not descend from it (%s): rewound or rewritten; not committing",
			basedOn, tip, status)
	}
	return nil
}

// descends reports whether tip is commit or descends from it.
func (c *Committer) descends(ctx context.Context, commit, tip string) (bool, error) {
	status, err := c.compareStatus(ctx, commit, tip)
	if err != nil {
		return false, err
	}
	return status == "ahead" || status == "identical", nil
}

// compareStatus returns the status of GitHub's compare API from base to
// head: "ahead" when head descends from base, "identical", "behind" or
// "diverged".
func (c *Committer) compareStatus(ctx context.Context, base, head string) (string, error) {
	comparePath := fmt.Sprintf("/repos/%s/%s/compare/%s...%s",
		c.RepoOwner, c.RepoName, url.PathEscape(base), url.PathEscape(head))
	body, resp, err := c.REST.Get(ctx, comparePath, nil)
	if err != nil {
		return "", wrapRetryable(err, resp)
	}
	if statusOf(resp) != http.StatusOK {
		return "", statusError(resp, "compare %s...%s", base, head)
	}
	var doc struct {
		Status string `json:"status"`
	}
	if jerr := json.Unmarshal(body, &doc); jerr != nil {
		return "", fmt.Errorf("decode compare %s...%s: %w", base, head, jerr)
	}
	return doc.Status, nil
}
