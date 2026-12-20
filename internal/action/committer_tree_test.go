package action

import (
	"context"
	"crypto/sha1" //nolint:gosec // mock tree ids, not security
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// mockGitData is the git data API state of a prRESTMock: trees as
// path → content maps, commits pointing at them, and the ref updates.
type mockGitData struct {
	commitTrees      map[string]string            // commit sha → tree sha
	trees            map[string]map[string]string // tree sha → path → content
	blobs            map[string]string            // blob sha → content, from POST /git/blobs
	commits          []mockCommit
	refUpdates       []mockRefUpdate
	refUpdateReplies []mockReply // served, in order, by the updateRefs mutation before it updates anything
	treeReplies      []mockReply // served, in order, by POST /git/trees before it creates anything
	// beforeTreeReply runs once, under the mock's lock, before the next
	// of treeReplies is served, such as to move the branch meanwhile.
	beforeTreeReply func(m *prRESTMock)
	// beforeRefUpdate runs once, under the mock's lock, before the next
	// updateRefs mutation, such as to move the branch meanwhile.
	beforeRefUpdate func(m *prRESTMock)
	// afterCommit runs, under the mock's lock, after POST /git/commits
	// creates a commit, such as to rewind the branch meanwhile.
	afterCommit func(m *prRESTMock)
	// lostReplies counts ref updates the mock applies and then answers
	// with 502, as when GitHub's answer is lost.
	lostReplies int
	// symlinks are the paths every tree holds as a symlink, mode 120000,
	// rather than a regular file.
	symlinks map[string]bool
}

type mockCommit struct {
	sha     string
	tree    string
	parents []string
	message string
}

type mockRefUpdate struct {
	branch string
	sha    string
}

// isGitDataCall reports whether the git data state serves req: the git
// data API.
func (m *prRESTMock) isGitDataCall(req *http.Request) bool {
	method, path := req.Method, req.URL.Path
	return strings.Contains(path, "/compare/") ||
		strings.Contains(path, "/git/commits") ||
		strings.Contains(path, "/git/trees") ||
		strings.HasSuffix(path, "/git/blobs") ||
		(method == http.MethodPost && path == "/graphql")
}

// mockTreeSHA derives a tree id from its files, so equal trees share it.
func mockTreeSHA(files map[string]string) string {
	hash := sha1.New() //nolint:gosec // mock tree ids, not security
	for _, path := range slices.Sorted(maps.Keys(files)) {
		hash.Write([]byte(path + "\x00" + files[path] + "\x00"))
	}
	return "tree-" + hex.EncodeToString(hash.Sum(nil))[:12]
}

// treeOfCommit returns the tree of commit; a commit the mock did not
// create holds an empty tree.
func (m *prRESTMock) treeOfCommit(commit string) string {
	if m.gitData.trees == nil {
		m.gitData.trees = map[string]map[string]string{}
		m.gitData.commitTrees = map[string]string{}
	}
	if tree, ok := m.gitData.commitTrees[commit]; ok {
		return tree
	}
	empty := map[string]string{}
	tree := mockTreeSHA(empty)
	m.gitData.trees[tree] = empty
	if commit != "" {
		m.gitData.commitTrees[commit] = tree
	}
	return tree
}

// isAncestor reports whether ancestor is reachable from commit through
// the parents of the commits the mock knows.
func (m *prRESTMock) isAncestor(ancestor, commit string) bool {
	pending := []string{commit}
	for len(pending) > 0 {
		current := pending[0]
		pending = pending[1:]
		for _, known := range m.gitData.commits {
			if known.sha != current {
				continue
			}
			if slices.Contains(known.parents, ancestor) {
				return true
			}
			pending = append(pending, known.parents...)
		}
	}
	return false
}

// fileOn returns the content of path on branch's tip.
func (m *prRESTMock) fileOn(branch, path string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	content, ok := m.gitData.trees[m.treeOfCommit(m.branchSHAs[branch])][path]
	return content, ok
}

// listTree answers GET /git/trees/<commit>[:<dir>] with the entries
// directly in dir of commit's tree, as GitHub does: 404 when dir holds
// nothing, and 422 when dir is a file.
func (m *prRESTMock) listTree(req *http.Request, h http.Header) *http.Response {
	commit, dir, _ := strings.Cut(strings.Split(req.URL.Path, "/git/trees/")[1], ":")
	files := m.gitData.trees[m.treeOfCommit(commit)]
	if _, isFile := files[dir]; isFile {
		return mkPRResp(req, http.StatusUnprocessableEntity, h, `{"message":"Invalid object requested"}`)
	}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	entries := map[string]map[string]string{}
	for filePath, content := range files {
		rest, ok := strings.CutPrefix(filePath, prefix)
		if !ok {
			continue
		}
		if name, _, nested := strings.Cut(rest, "/"); nested {
			entries[name] = map[string]string{"path": name, "mode": "040000", "type": "tree", "sha": "tree-" + name}
			continue
		}
		mode := "100644"
		if m.gitData.symlinks[filePath] {
			mode = "120000"
		}
		entries[rest] = map[string]string{"path": rest, "mode": mode, "type": "blob", "sha": gitBlobSHA([]byte(content))}
	}
	if dir != "" && len(entries) == 0 {
		return mkPRResp(req, http.StatusNotFound, h, `{"message":"Not Found"}`)
	}
	body, _ := json.Marshal(map[string]any{"tree": slices.Collect(maps.Values(entries)), "truncated": false})
	return mkPRResp(req, http.StatusOK, h, string(body))
}

func (m *prRESTMock) serveGitData(req *http.Request, h http.Header) *http.Response {
	path := req.URL.Path
	switch {
	case req.Method == http.MethodGet && strings.Contains(path, "/git/trees/"):
		return m.listTree(req, h)
	case req.Method == http.MethodGet && strings.Contains(path, "/compare/"):
		base, head, _ := strings.Cut(strings.Split(path, "/compare/")[1], "...")
		status := "diverged"
		switch {
		case base == head:
			status = "identical"
		case m.isAncestor(base, head):
			status = "ahead"
		case m.isAncestor(head, base):
			status = "behind"
		}
		return mkPRResp(req, http.StatusOK, h, `{"status":"`+status+`"}`)
	case req.Method == http.MethodGet && strings.Contains(path, "/git/commits/"):
		commit := path[strings.LastIndex(path, "/")+1:]
		return mkPRResp(req, http.StatusOK, h, `{"sha":"`+commit+`","tree":{"sha":"`+m.treeOfCommit(commit)+`"}}`)
	case req.Method == http.MethodPost && strings.HasSuffix(path, "/git/trees"):
		if len(m.gitData.treeReplies) > 0 {
			if hook := m.gitData.beforeTreeReply; hook != nil {
				m.gitData.beforeTreeReply = nil
				hook(m)
			}
			reply := m.gitData.treeReplies[0]
			m.gitData.treeReplies = m.gitData.treeReplies[1:]
			return mkPRResp(req, reply.status, h, reply.body)
		}
		var doc struct {
			BaseTree string `json:"base_tree"`
			Tree     []struct {
				Path, SHA string
				Content   *string
			}
		}
		bodyBytes, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(bodyBytes, &doc)
		m.treeOfCommit("")
		files := maps.Clone(m.gitData.trees[doc.BaseTree])
		if files == nil {
			files = map[string]string{}
		}
		for _, entry := range doc.Tree {
			if entry.Content != nil {
				files[entry.Path] = *entry.Content
				continue
			}
			content, known := m.gitData.blobs[entry.SHA]
			if !known {
				return mkPRResp(req, http.StatusUnprocessableEntity, h, `{"message":"unknown blob"}`)
			}
			files[entry.Path] = content
		}
		tree := mockTreeSHA(files)
		m.gitData.trees[tree] = files
		return mkPRResp(req, http.StatusCreated, h, `{"sha":"`+tree+`"}`)
	case req.Method == http.MethodPost && strings.HasSuffix(path, "/git/blobs"):
		var doc struct{ Content, Encoding string }
		bodyBytes, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(bodyBytes, &doc)
		content, err := base64.StdEncoding.DecodeString(doc.Content)
		if doc.Encoding != "base64" || err != nil {
			return mkPRResp(req, http.StatusUnprocessableEntity, h, `{"message":"bad blob"}`)
		}
		if m.gitData.blobs == nil {
			m.gitData.blobs = map[string]string{}
		}
		sha := gitBlobSHA(content)
		m.gitData.blobs[sha] = string(content)
		return mkPRResp(req, http.StatusCreated, h, `{"sha":"`+sha+`"}`)
	case req.Method == http.MethodPost && strings.HasSuffix(path, "/git/commits"):
		var doc struct {
			Message, Tree string
			Parents       []string
		}
		bodyBytes, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(bodyBytes, &doc)
		m.treeOfCommit("")
		sha := "commit-" + strconv.Itoa(len(m.gitData.commits)+1)
		m.gitData.commits = append(m.gitData.commits, mockCommit{sha: sha, tree: doc.Tree, parents: doc.Parents, message: doc.Message})
		m.gitData.commitTrees[sha] = doc.Tree
		if m.gitData.afterCommit != nil {
			m.gitData.afterCommit(m)
		}
		return mkPRResp(req, http.StatusCreated, h, `{"sha":"`+sha+`","html_url":"https://github.com/o/r/commit/`+sha+`"}`)
	case req.Method == http.MethodPost && path == "/graphql":
		return m.serveUpdateRefs(req, h)
	}
	return mkPRResp(req, http.StatusNotFound, h, `{}`)
}

// serveUpdateRefs serves the updateRefs mutation as GitHub does: the
// branch moves only while it points at beforeOid and as a
// fast-forward, else the answer carries GraphQL errors.
func (m *prRESTMock) serveUpdateRefs(req *http.Request, h http.Header) *http.Response {
	if hook := m.gitData.beforeRefUpdate; hook != nil {
		m.gitData.beforeRefUpdate = nil
		hook(m)
	}
	if len(m.gitData.refUpdateReplies) > 0 {
		reply := m.gitData.refUpdateReplies[0]
		m.gitData.refUpdateReplies = m.gitData.refUpdateReplies[1:]
		return mkPRResp(req, reply.status, h, reply.body)
	}
	var doc struct {
		Query     string
		Variables struct {
			RepositoryID string `json:"repositoryId"`
			RefUpdates   []struct {
				Name, BeforeOid, AfterOid string
				Force                     bool
			}
		}
	}
	bodyBytes, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(bodyBytes, &doc)
	refused := func(message string) *http.Response {
		return mkPRResp(req, http.StatusOK, h, `{"data":{"updateRefs":null},"errors":[{"message":"`+message+`"}]}`)
	}
	if !strings.Contains(doc.Query, "updateRefs") || doc.Variables.RepositoryID != mockRepositoryID || len(doc.Variables.RefUpdates) != 1 {
		return refused("unexpected request")
	}
	update := doc.Variables.RefUpdates[0]
	branch := strings.TrimPrefix(update.Name, "refs/heads/")
	if m.branchSHAs[branch] != update.BeforeOid {
		return refused("Expected " + update.Name + " to point to " + update.BeforeOid)
	}
	fastForward := false
	for _, commit := range m.gitData.commits {
		if commit.sha == update.AfterOid && slices.Contains(commit.parents, update.BeforeOid) {
			fastForward = true
		}
	}
	if update.Force || !fastForward {
		return refused("not a fast forward")
	}
	m.branchSHAs[branch] = update.AfterOid
	m.gitData.refUpdates = append(m.gitData.refUpdates, mockRefUpdate{branch: branch, sha: update.AfterOid})
	if m.gitData.lostReplies > 0 {
		m.gitData.lostReplies--
		return mkPRResp(req, http.StatusBadGateway, h, `{}`)
	}
	return mkPRResp(req, http.StatusOK, h, `{"data":{"updateRefs":{"clientMutationId":null}}}`)
}

// mockRepositoryID is the node ID prRESTMock gives the repository.
const mockRepositoryID = "R_repo"

// newGraphQLPR returns a GraphQL client served by mock.
func newGraphQLPR(t *testing.T, mock http.RoundTripper) *githubapi.GraphQL {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: mock, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return gql
}

const treeMarkdown = "# Me\n<img src=\".cache/isocalendar.svg\">\n"

func newTreeCommitter(t *testing.T, mock *prRESTMock, action string, retries int) *Committer {
	t.Helper()
	return &Committer{
		REST: newRESTPR(t, mock), GraphQL: newGraphQLPR(t, mock),
		Policy:    RetryPolicy{Retries: retries, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch: "main", RunID: "12345",
		Filename: "README.md",
		Message:  "metrics",
		Author:   CommitterAuthor{Name: "m", Email: "m@x"},
		Action:   action,
		Body:     []byte(treeMarkdown),
		Files: []CommitFile{
			{Path: ".cache/isocalendar.svg", Body: []byte(sampleSVG)},
			{Path: ".cache/languages.svg", Body: []byte("<svg/>")},
		},
	}
}

// TestCommitter_TreeCommit_OneCommit verifies that with Files the
// commit path puts the markdown and every file in a single commit on the
// branch tip, through the git data API instead of the contents API.
func TestCommitter_TreeCommit_OneCommit(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	committer := newTreeCommitter(t, mock, "commit", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.gitData.commits) != 1 {
		t.Fatalf("commits = %+v, want one", mock.gitData.commits)
	}
	commit := mock.gitData.commits[0]
	if !slices.Equal(commit.parents, []string{"tipsha"}) || commit.message != "metrics" {
		t.Errorf("commit = %+v, want parent tipsha and message metrics", commit)
	}
	if mock.branchSHAs["main"] != commit.sha {
		t.Errorf("main tip = %q, want %q", mock.branchSHAs["main"], commit.sha)
	}
	for path, want := range map[string]string{
		"README.md":              treeMarkdown,
		".cache/isocalendar.svg": sampleSVG,
		".cache/languages.svg":   "<svg/>",
	} {
		if got, ok := mock.fileOn("main", path); !ok || got != want {
			t.Errorf("%s on main = %q, %v; want %q", path, got, ok, want)
		}
	}
	if len(mock.contentPuts) != 0 {
		t.Errorf("contents PUTs = %+v, want none", mock.contentPuts)
	}
	if committer.Skipped {
		t.Error("Skipped = true, want false")
	}
	if want := "https://github.com/o/r/blob/main/README.md"; committer.MetricsURL != want {
		t.Errorf("MetricsURL = %q, want %q", committer.MetricsURL, want)
	}
}

// TestCommitter_TreeCommit_UnchangedSkips verifies that a branch already
// holding every file gets no commit and no ref update.
func TestCommitter_TreeCommit_UnchangedSkips(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	again := newTreeCommitter(t, mock, "commit", 0)
	if err := again.Run(context.Background()); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if !again.Skipped {
		t.Error("Skipped = false, want true when the branch holds every file")
	}
	if len(mock.gitData.commits) != 1 || len(mock.gitData.refUpdates) != 1 {
		t.Errorf("commits, ref updates = %d, %d; want 1, 1", len(mock.gitData.commits), len(mock.gitData.refUpdates))
	}
}

// TestCommitter_TreeCommit_ChangedFileCommits verifies that a change to
// a cache file alone is committed.
func TestCommitter_TreeCommit_ChangedFileCommits(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	changed := newTreeCommitter(t, mock, "commit", 0)
	changed.Files[1].Body = []byte("<svg>new</svg>")
	if err := changed.Run(context.Background()); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if changed.Skipped || len(mock.gitData.commits) != 2 {
		t.Fatalf("Skipped, commits = %v, %d; want false, 2", changed.Skipped, len(mock.gitData.commits))
	}
	if got, _ := mock.fileOn("main", ".cache/languages.svg"); got != "<svg>new</svg>" {
		t.Errorf(".cache/languages.svg on main = %q, want the new content", got)
	}
}

// TestCommitter_TreeCommit_DefaultBranch verifies that an empty Branch
// commits onto the repository's default branch.
func TestCommitter_TreeCommit_DefaultBranch(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.defaultBranch = "trunk"
	mock.branchSHAs["trunk"] = "trunksha"
	mock.existingBranches["trunk"] = true
	committer := newTreeCommitter(t, mock, "commit", 0)
	committer.Branch = ""
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.gitData.refUpdates) != 1 || mock.gitData.refUpdates[0].branch != "trunk" {
		t.Errorf("ref updates = %+v, want one on trunk", mock.gitData.refUpdates)
	}
	if want := "https://github.com/o/r/blob/trunk/README.md"; committer.MetricsURL != want {
		t.Errorf("MetricsURL = %q, want %q", committer.MetricsURL, want)
	}
}

// TestCommitter_TreeCommit_RetriesMovedBranch verifies that a ref update
// refused as not a fast-forward is retried from the branch's new tip,
// and fails the run when no retry is left.
func TestCommitter_TreeCommit_RetriesMovedBranch(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	// Someone else commits OTHER.md onto main while the first attempt
	// runs, which is why its ref update is refused.
	mock.gitData.beforeRefUpdate = func(moved *prRESTMock) {
		files := map[string]string{"OTHER.md": "theirs"}
		tree := mockTreeSHA(files)
		moved.gitData.trees[tree] = files
		moved.gitData.commitTrees["theirs"] = tree
		moved.gitData.commits = append(moved.gitData.commits, mockCommit{sha: "theirs", tree: tree, parents: []string{"tipsha"}})
		moved.branchSHAs["main"] = "theirs"
	}
	if err := newTreeCommitter(t, mock, "commit", 1).Run(context.Background()); err != nil {
		t.Fatalf("Run with a retry: %v", err)
	}
	if len(mock.gitData.refUpdates) != 1 {
		t.Fatalf("ref updates = %+v, want one", mock.gitData.refUpdates)
	}
	final := mock.gitData.commits[len(mock.gitData.commits)-1]
	if final.sha != mock.branchSHAs["main"] || !slices.Equal(final.parents, []string{"theirs"}) {
		t.Errorf("final commit = %+v, main = %q; want main at a commit on the moved tip", final, mock.branchSHAs["main"])
	}
	for path, want := range map[string]string{"OTHER.md": "theirs", "README.md": treeMarkdown, ".cache/isocalendar.svg": sampleSVG} {
		if got, ok := mock.fileOn("main", path); !ok || got != want {
			t.Errorf("%s on main = %q, %v; want %q", path, got, ok, want)
		}
	}

	noRetry := newPRRESTMock()
	noRetry.gitData.beforeRefUpdate = moveMainWith(map[string]string{"OTHER.md": "theirs"})
	if err := newTreeCommitter(t, noRetry, "commit", 0).Run(context.Background()); err == nil {
		t.Error("Run without retries succeeded, want the refused ref update to fail it")
	}
}

// TestCommitter_TreeCommit_PullRequest verifies that the pull-request
// path commits every file onto the run's head branch in one commit and
// opens the pull request from it.
func TestCommitter_TreeCommit_PullRequest(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	committer := newTreeCommitter(t, mock, "pull-request", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.gitData.refUpdates) != 1 || mock.gitData.refUpdates[0].branch != rerunHead {
		t.Fatalf("ref updates = %+v, want one on %s", mock.gitData.refUpdates, rerunHead)
	}
	if parents := mock.gitData.commits[0].parents; !slices.Equal(parents, []string{"tipsha"}) {
		t.Errorf("head commit parents = %v, want main's tip", parents)
	}
	if _, ok := mock.fileOn(rerunHead, ".cache/isocalendar.svg"); !ok {
		t.Errorf(".cache/isocalendar.svg missing on %s", rerunHead)
	}
	if mock.branchSHAs["main"] != "tipsha" {
		t.Errorf("main moved to %q, want it untouched", mock.branchSHAs["main"])
	}
	if committer.PRNumber != 42 || committer.MetricsURL != pullURL(42) {
		t.Errorf("PRNumber, MetricsURL = %d, %q; want 42, %q", committer.PRNumber, committer.MetricsURL, pullURL(42))
	}

	// A rerun finds the head already holding every file: no new commit,
	// and the open pull request is reused.
	rerun := newTreeCommitter(t, mock, "pull-request", 0)
	if err := rerun.Run(context.Background()); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if len(mock.gitData.commits) != 1 || rerun.PRNumber != 42 {
		t.Errorf("commits, PRNumber after rerun = %d, %d; want 1, 42", len(mock.gitData.commits), rerun.PRNumber)
	}
}

// TestCommitter_TreeCommit_PullRequestBaseHolds verifies that the
// pull-request path skips, before creating the head branch, when the
// base branch already holds every file.
func TestCommitter_TreeCommit_PullRequestBaseHolds(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("commit Run: %v", err)
	}
	committer := newTreeCommitter(t, mock, "pull-request", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("pull-request Run: %v", err)
	}
	if !committer.Skipped {
		t.Error("Skipped = false, want true when main holds every file")
	}
	if len(mock.refPosts) != 0 || len(mock.pulls) != 0 {
		t.Errorf("ref posts, pulls = %v, %v; want none", mock.refPosts, mock.pulls)
	}
}

// TestCommitter_TreeCommit_CleansFilename verifies that a filename with
// a "./" segment is committed at its clean tree path.
func TestCommitter_TreeCommit_CleansFilename(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	committer := newTreeCommitter(t, mock, "commit", 0)
	committer.Filename = "./README.md"
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, ok := mock.fileOn("main", "README.md"); !ok || got != treeMarkdown {
		t.Errorf("README.md on main = %q, %v; want the markdown", got, ok)
	}
	if _, ok := mock.fileOn("main", "./README.md"); ok {
		t.Error("./README.md committed as a tree path")
	}
	if want := "https://github.com/o/r/blob/main/README.md"; committer.MetricsURL != want {
		t.Errorf("MetricsURL = %q, want %q", committer.MetricsURL, want)
	}
}

// TestCommitter_TreeCommit_ProtectedBranchNotRetried verifies that a
// refusal on a branch that has not moved, such as a protected branch,
// fails the run without sending the update again.
func TestCommitter_TreeCommit_ProtectedBranchNotRetried(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.refUpdateReplies = []mockReply{{
		status: http.StatusOK,
		body:   `{"data":{"updateRefs":null},"errors":[{"message":"Protected branch update failed for refs/heads/main."}]}`,
	}}
	err := newTreeCommitter(t, mock, "commit", 2).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Protected branch") {
		t.Errorf("Run err = %v, want the protected branch refusal", err)
	}
	if got := mock.callCount("POST /graphql"); got != 1 {
		t.Errorf("ref updates attempted = %d, want 1", got)
	}
}

// TestCommitter_TreeCommit_RetriesServerError verifies that a 5xx from
// the git data API is retried.
func TestCommitter_TreeCommit_RetriesServerError(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.treeReplies = []mockReply{{status: http.StatusBadGateway, body: `{}`}}
	if err := newTreeCommitter(t, mock, "commit", 1).Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.gitData.refUpdates) != 1 {
		t.Errorf("ref updates = %+v, want one after the retry", mock.gitData.refUpdates)
	}
}

// TestCommitter_MissingBranchBesideLongerName verifies that a missing
// committer_branch is reported as missing when another branch's name
// starts with it, on the contents path and the tree path alike.
func TestCommitter_MissingBranchBesideLongerName(t *testing.T) {
	t.Parallel()
	for name, withFiles := range map[string]bool{"contents": false, "tree": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mock := newPRRESTMock()
			mock.existingBranches["metrics-old"] = true
			committer := newTreeCommitter(t, mock, "commit", 0)
			committer.Branch = "metrics"
			if !withFiles {
				committer.Files = nil
			}
			err := committer.Run(context.Background())
			if err == nil || !strings.Contains(err.Error(), `branch "metrics" does not exist`) {
				t.Errorf("Run err = %v, want branch \"metrics\" reported missing", err)
			}
		})
	}
}

// TestCommitter_TreeCommit_LostRefUpdateAnswer verifies that a retry
// finding the branch updated by an attempt whose answer was lost
// reports the commit and its MetricsURL, not a skip.
func TestCommitter_TreeCommit_LostRefUpdateAnswer(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.lostReplies = 1
	committer := newTreeCommitter(t, mock, "commit", 1)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if committer.Skipped || len(mock.gitData.commits) != 1 {
		t.Errorf("Skipped, commits = %v, %d; want false, 1", committer.Skipped, len(mock.gitData.commits))
	}
	if want := "https://github.com/o/r/blob/main/README.md"; committer.MetricsURL != want {
		t.Errorf("MetricsURL = %q, want %q", committer.MetricsURL, want)
	}
}

// moveMainWith returns a beforeRefUpdate hook that commits files onto main
// on top of its tip, as another writer would while an attempt runs.
func moveMainWith(files map[string]string) func(*prRESTMock) {
	return func(moved *prRESTMock) {
		moved.commitOnMain("theirs", files)
	}
}

// commitOnMain commits files as sha on top of main's tip and moves main
// to it.
func (m *prRESTMock) commitOnMain(sha string, files map[string]string) {
	tip := m.branchSHAs["main"]
	merged := maps.Clone(m.gitData.trees[m.treeOfCommit(tip)])
	maps.Copy(merged, files)
	tree := mockTreeSHA(merged)
	m.gitData.trees[tree] = merged
	m.gitData.commitTrees[sha] = tree
	m.gitData.commits = append(m.gitData.commits, mockCommit{sha: sha, tree: tree, parents: []string{tip}})
	m.branchSHAs["main"] = sha
}

// TestCommitter_TreeCommit_RefusesOverwritingOtherEdit verifies that a
// retry on a branch another writer moved fails, without a retry or a
// ref update, when that writer changed one of the output files, and
// leaves the other writer's content in place.
func TestCommitter_TreeCommit_RefusesOverwritingOtherEdit(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.beforeRefUpdate = moveMainWith(map[string]string{"README.md": "their edit"})
	err := newTreeCommitter(t, mock, "commit", 3).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("Run err = %v, want a conflict naming README.md", err)
	}
	if strings.Contains(err.Error(), ".cache/") {
		t.Errorf("Run err = %v, want only README.md named", err)
	}
	if got := mock.callCount("POST /graphql"); got != 1 {
		t.Errorf("ref updates attempted = %d, want only the refused one", got)
	}
	if got, _ := mock.fileOn("main", "README.md"); got != "their edit" {
		t.Errorf("README.md on main = %q, want the other writer's edit kept", got)
	}
}

// TestCommitter_TreeCommit_OtherEditEqualToOursIsNoConflict verifies
// that a moved branch whose new commits wrote the same content as this
// commit does is not a conflict.
func TestCommitter_TreeCommit_OtherEditEqualToOursIsNoConflict(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.beforeRefUpdate = moveMainWith(map[string]string{"README.md": treeMarkdown, "OTHER.md": "theirs"})
	committer := newTreeCommitter(t, mock, "commit", 1)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := mock.fileOn("main", ".cache/isocalendar.svg"); got != sampleSVG {
		t.Errorf(".cache/isocalendar.svg on main = %q, want it committed", got)
	}
	if got, _ := mock.fileOn("main", "OTHER.md"); got != "theirs" {
		t.Errorf("OTHER.md on main = %q, want it kept", got)
	}
}

func TestGitBlobSHA(t *testing.T) {
	t.Parallel()
	// git hash-object of "hello\n".
	if got := gitBlobSHA([]byte("hello\n")); got != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Errorf("gitBlobSHA = %s", got)
	}
}

// TestCommitter_TreeCommit_RefusesRewoundBranch verifies that a branch
// rewound to an ancestor while an attempt runs is not moved forward
// again: updateRefs refuses the update, the branch no longer pointing
// at its beforeOid, and the retry refuses a tip that does not descend
// from the first one.
func TestCommitter_TreeCommit_RefusesRewoundBranch(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	// main is at tipsha, whose parent is older.
	mock.treeOfCommit("older")
	mock.gitData.commits = append(mock.gitData.commits, mockCommit{sha: "tipsha", parents: []string{"older"}})
	mock.gitData.afterCommit = func(rewound *prRESTMock) {
		if rewound.branchSHAs["main"] == "tipsha" {
			rewound.branchSHAs["main"] = "older"
		}
	}
	err := newTreeCommitter(t, mock, "commit", 3).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rewound or rewritten") {
		t.Fatalf("Run err = %v, want the rewound branch refused", err)
	}
	if got := mock.callCount("POST /graphql"); got != 1 || len(mock.gitData.refUpdates) != 0 {
		t.Errorf("ref updates attempted, applied = %d, %d; want only the refused one", got, len(mock.gitData.refUpdates))
	}
	if mock.branchSHAs["main"] != "older" {
		t.Errorf("main = %q, want it left at older", mock.branchSHAs["main"])
	}
}

// TestCommitter_TreeCommit_ForbiddenNotRetried verifies that an HTTP
// 4xx answer to updateRefs, such as a token without write access, fails
// the run without a retry.
func TestCommitter_TreeCommit_ForbiddenNotRetried(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.refUpdateReplies = []mockReply{{status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`}}
	err := newTreeCommitter(t, mock, "commit", 2).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("Run err = %v, want the 403", err)
	}
	if got := mock.callCount("POST /graphql"); got != 1 {
		t.Errorf("ref updates attempted = %d, want 1", got)
	}
}

// TestCommitter_TreeCommit_RateLimitRetried verifies that a rate-limited
// updateRefs on a branch that has not moved is sent again, not taken as
// a refusal.
func TestCommitter_TreeCommit_RateLimitRetried(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.refUpdateReplies = []mockReply{{
		status: http.StatusOK,
		body:   `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`,
	}}
	if err := newTreeCommitter(t, mock, "commit", 1).Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := mock.callCount("POST /graphql"); got != 2 || len(mock.gitData.refUpdates) != 1 {
		t.Errorf("ref updates attempted, applied = %d, %d; want 2, 1", got, len(mock.gitData.refUpdates))
	}
}

// TestCommitter_TreeCommit_NonUTF8BodyAsBlob verifies that a markdown
// body that is not valid UTF-8 reaches the branch byte for byte, stored
// as a base64 blob instead of inline JSON content.
func TestCommitter_TreeCommit_NonUTF8BodyAsBlob(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	committer := newTreeCommitter(t, mock, "commit", 0)
	committer.Body = []byte("Z\xfcrich\n")
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := mock.fileOn("main", "README.md"); got != "Z\xfcrich\n" {
		t.Errorf("README.md on main = %q, want the bytes unchanged", got)
	}
	if got := mock.callCount("POST /repos/o/r/git/blobs"); got != 1 {
		t.Errorf("blobs created = %d, want 1 (only the markdown)", got)
	}
}

// TestCommitter_TreeCommit_LostAnswerOtherWriterCommitted verifies that
// after a ref update without an answer, a retry finding the files
// committed by another writer, not by the update, reports a skip.
func TestCommitter_TreeCommit_LostAnswerOtherWriterCommitted(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.beforeRefUpdate = moveMainWith(map[string]string{
		"README.md":              treeMarkdown,
		".cache/isocalendar.svg": sampleSVG,
		".cache/languages.svg":   "<svg/>",
	})
	mock.gitData.refUpdateReplies = []mockReply{{status: http.StatusBadGateway, body: `{}`}}
	committer := newTreeCommitter(t, mock, "commit", 1)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !committer.Skipped || committer.MetricsURL != "" {
		t.Errorf("Skipped, MetricsURL = %v, %q; want true, empty", committer.Skipped, committer.MetricsURL)
	}
	if mock.branchSHAs["main"] != "theirs" {
		t.Errorf("main = %q, want the other writer's commit", mock.branchSHAs["main"])
	}
}

// TestCommitter_TreeCommit_RefusesRewindToCheckedTip verifies that the
// tip a retry checked becomes the base of the next check: a branch
// rewound from it to an older commit, which still descends from the
// first tip read, is refused.
func TestCommitter_TreeCommit_RefusesRewindToCheckedTip(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.beforeRefUpdate = func(moved *prRESTMock) {
		moved.commitOnMain("mid", map[string]string{"OTHER.md": "one"})
		moved.commitOnMain("theirs", map[string]string{"OTHER.md": "two"})
		moved.gitData.beforeRefUpdate = func(rewound *prRESTMock) {
			rewound.branchSHAs["main"] = "mid"
		}
	}
	err := newTreeCommitter(t, mock, "commit", 3).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rewound or rewritten") {
		t.Fatalf("Run err = %v, want the rewind from theirs to mid refused", err)
	}
	if len(mock.gitData.refUpdates) != 0 || mock.branchSHAs["main"] != "mid" {
		t.Errorf("ref updates, main = %d, %q; want none, mid", len(mock.gitData.refUpdates), mock.branchSHAs["main"])
	}
}

// TestCommitter_TreeCommit_TreeFailureKeepsFirstTip verifies that the
// first tip read is the base of the conflict check even when that
// attempt failed before a commit: another writer's edit made before the
// retry is not overwritten.
func TestCommitter_TreeCommit_TreeFailureKeepsFirstTip(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.gitData.treeReplies = []mockReply{{status: http.StatusBadGateway, body: `{}`}}
	mock.gitData.beforeTreeReply = moveMainWith(map[string]string{"README.md": "their edit"})
	err := newTreeCommitter(t, mock, "commit", 2).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("Run err = %v, want a conflict naming README.md", err)
	}
	if got, _ := mock.fileOn("main", "README.md"); got != "their edit" {
		t.Errorf("README.md on main = %q, want the other writer's edit kept", got)
	}
}

// TestCommitter_TreeCommit_PullRequestHeadAfterBaseMoved verifies that
// the pull-request path publishes no URL when opening the pull request
// fails, and that a rerun commits on the head branch it left even after
// the base branch moved on: the head's own tip, not the base's, is the
// retry baseline.
func TestCommitter_TreeCommit_PullRequestHeadAfterBaseMoved(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.pullReplies = []mockReply{{status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`}}
	first := newTreeCommitter(t, mock, "pull-request", 0)
	if err := first.Run(context.Background()); err == nil {
		t.Fatal("Run succeeded, want the refused pull request to fail it")
	}
	if first.MetricsURL != "" {
		t.Errorf("MetricsURL = %q, want none without a pull request", first.MetricsURL)
	}
	headTip := mock.branchSHAs[rerunHead]
	mock.commitOnMain("theirs", map[string]string{"OTHER.md": "theirs"})

	rerun := newTreeCommitter(t, mock, "pull-request", 0)
	rerun.Body = []byte(treeMarkdown + "more\n")
	if err := rerun.Run(context.Background()); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	final := mock.gitData.commits[len(mock.gitData.commits)-1]
	if mock.branchSHAs[rerunHead] != final.sha || !slices.Equal(final.parents, []string{headTip}) {
		t.Errorf("head = %q, final commit = %+v; want a commit on the head's tip %s", mock.branchSHAs[rerunHead], final, headTip)
	}
	if rerun.PRNumber != 42 || rerun.MetricsURL != pullURL(42) {
		t.Errorf("PRNumber, MetricsURL = %d, %q; want 42, %q", rerun.PRNumber, rerun.MetricsURL, pullURL(42))
	}
}

// TestCommitter_TreeCommit_RefusesReplacingDirectory verifies that a
// file path where the branch holds a directory fails without a retry,
// creating no tree or commit, so the directory is not replaced.
func TestCommitter_TreeCommit_RefusesReplacingDirectory(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.commitOnMain("withdir", map[string]string{"README.md/notes.txt": "notes"})
	err := newTreeCommitter(t, mock, "commit", 2).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "README.md is a dir") {
		t.Fatalf("Run err = %v, want README.md refused as a directory", err)
	}
	if got := mock.callCount("POST /repos/o/r/git/trees"); got != 0 || len(mock.gitData.refUpdates) != 0 {
		t.Errorf("trees created, ref updates = %d, %d; want none", got, len(mock.gitData.refUpdates))
	}
}

// TestCommitter_TreeCommit_UnchangedWritesNothing verifies that a
// branch already holding every file is skipped from reads alone,
// creating no tree.
func TestCommitter_TreeCommit_UnchangedWritesNothing(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	trees := mock.callCount("POST /repos/o/r/git/trees")
	again := newTreeCommitter(t, mock, "commit", 0)
	if err := again.Run(context.Background()); err != nil || !again.Skipped {
		t.Fatalf("second Run = %v, Skipped %v; want a skip", err, again.Skipped)
	}
	if got := mock.callCount("POST /repos/o/r/git/trees"); got != trees {
		t.Errorf("trees created by the skipped run = %d, want 0", got-trees)
	}
}

// TestCommitter_TreeCommit_SettlesOlderPendingUpdate verifies that every
// commit whose ref update got no answer is kept: a branch holding the
// files through an older one reports that commit's URL, not a skip.
func TestCommitter_TreeCommit_SettlesOlderPendingUpdate(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	committer := newTreeCommitter(t, mock, "commit", 0)
	committer.pendingUpdates = []pendingUpdate{
		{commit: mock.branchSHAs["main"], metricsURL: "applied-url"},
		{commit: "unapplied", metricsURL: "unapplied-url"},
	}
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if committer.Skipped || committer.MetricsURL != "applied-url" {
		t.Errorf("Skipped, MetricsURL = %v, %q; want false, applied-url", committer.Skipped, committer.MetricsURL)
	}
}

// TestCommitter_TreeCommit_RefusesReplacingSymlink verifies that an
// output path the branch holds as a symlink fails without creating a
// tree, though the contents API reports a symlink to a file as a file.
func TestCommitter_TreeCommit_RefusesReplacingSymlink(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.commitOnMain("withlink", map[string]string{".cache/isocalendar.svg": "../README.md"})
	mock.gitData.symlinks = map[string]bool{".cache/isocalendar.svg": true}
	err := newTreeCommitter(t, mock, "commit", 2).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), ".cache/isocalendar.svg is a symlink") {
		t.Fatalf("Run err = %v, want .cache/isocalendar.svg refused as a symlink", err)
	}
	if got := mock.callCount("POST /repos/o/r/git/trees"); got != 0 || len(mock.gitData.refUpdates) != 0 {
		t.Errorf("trees created, ref updates = %d, %d; want none", got, len(mock.gitData.refUpdates))
	}
}

// TestCommitter_TreeCommit_RefusesRevertOfAppliedPendingCommit verifies
// that when the branch holds a commit whose ref update got no answer,
// another writer's change on top of it is a conflict, even one back to
// the content the branch held before.
func TestCommitter_TreeCommit_RefusesRevertOfAppliedPendingCommit(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.commitOnMain("base", map[string]string{".cache/isocalendar.svg": "<svg>old</svg>"})
	if err := newTreeCommitter(t, mock, "commit", 0).Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	applied := mock.branchSHAs["main"]
	mock.commitOnMain("revert", map[string]string{".cache/isocalendar.svg": "<svg>old</svg>"})

	committer := newTreeCommitter(t, mock, "commit", 0)
	committer.basedOn = "base"
	committer.pendingUpdates = []pendingUpdate{{commit: applied, metricsURL: "applied-url"}}
	err := committer.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), ".cache/isocalendar.svg") {
		t.Fatalf("Run err = %v, want a conflict naming .cache/isocalendar.svg", err)
	}
	if got, _ := mock.fileOn("main", ".cache/isocalendar.svg"); got != "<svg>old</svg>" {
		t.Errorf(".cache/isocalendar.svg on main = %q, want the other writer's revert kept", got)
	}
}
