package action

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// prRESTMock satisfies the GitHub REST surface the PR / merge paths
// touch (repo lookup, ref CRUD, contents GET/PUT, pulls POST/GET, merge
// PUT). It keeps branches, files and pull requests as state and answers
// as GitHub does: creating an existing ref or a second open pull request
// for the same head is refused with 422, and so is deleting a missing
// ref. It records every method+path for ordering assertions.
type prRESTMock struct {
	mu               sync.Mutex
	defaultBranch    string
	branchSHAs       map[string]string // baseBranch → tip SHA
	existingBranches map[string]bool   // refs/heads/<branch> existence
	contentsFor      map[string]string // "branch/path" → contents API response for GET /contents/...
	prNumber         int               // number given to the first created pull request
	mergeStatus      int
	pullReplies      []mockReply // served, in order, by POST /pulls before it creates anything
	deleteReplies    []mockReply // served, in order, by DELETE /git/refs before it deletes anything
	pulls            []mockPull
	refPosts         []string      // request bodies of POST /git/refs
	contentPuts      []mockFilePut // PUT /contents requests
	calls            []string      // "METHOD path" history
}

// mockReply is a canned response a prRESTMock serves instead of
// applying the request to its state.
type mockReply struct {
	status int
	body   string
}

type mockPull struct {
	number int
	head   string
	base   string
	open   bool
}

type mockFilePut struct {
	branch string
	path   string
	sha    string // "sha" sent with the request; "" creates the file
}

func newPRRESTMock() *prRESTMock {
	return &prRESTMock{
		defaultBranch:    "main",
		branchSHAs:       map[string]string{"main": "tipsha"},
		existingBranches: map[string]bool{"main": true},
		contentsFor:      map[string]string{},
		prNumber:         42,
		mergeStatus:      http.StatusOK,
	}
}

// callCount returns how many recorded calls equal call ("METHOD path").
func (m *prRESTMock) callCount(call string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, recorded := range m.calls {
		if recorded == call {
			count++
		}
	}
	return count
}

func pullURL(number int) string {
	return "https://github.com/o/r/pull/" + strconv.Itoa(number)
}

// refJSON returns the git refs API object of an existing branch.
func (m *prRESTMock) refJSON(branch string) string {
	sha := m.branchSHAs[branch]
	if sha == "" {
		sha = "deadbeef"
	}
	return `{"ref":"refs/heads/` + branch + `","object":{"sha":"` + sha + `"}}`
}

func (m *prRESTMock) record(method, path string) {
	m.calls = append(m.calls, method+" "+path)
}

func (m *prRESTMock) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := req.URL.Path
	method := req.Method
	m.record(method, path)
	h := http.Header{"Content-Type": []string{"application/json"}}
	switch {
	case method == http.MethodGet && strings.HasSuffix(path, "/repos/o/r"):
		body := `{"default_branch":"` + m.defaultBranch + `"}`
		return mkPRResp(req, http.StatusOK, h, body), nil
	case method == http.MethodGet && strings.Contains(path, "/git/ref/heads/"):
		branch := strings.TrimPrefix(path, "/repos/o/r/git/ref/heads/")
		if !m.existingBranches[branch] {
			return mkPRResp(req, http.StatusNotFound, h, `{"message":"Not Found"}`), nil
		}
		return mkPRResp(req, http.StatusOK, h, m.refJSON(branch)), nil
	case method == http.MethodGet && strings.Contains(path, "/git/refs/heads/"):
		branch := strings.TrimPrefix(path, "/repos/o/r/git/refs/heads/")
		if m.existingBranches[branch] {
			return mkPRResp(req, http.StatusOK, h, m.refJSON(branch)), nil
		}
		// Without an exact match GitHub lists the refs the name prefixes.
		prefixed := []string{}
		for existing := range m.existingBranches {
			if strings.HasPrefix(existing, branch) {
				prefixed = append(prefixed, m.refJSON(existing))
			}
		}
		if len(prefixed) == 0 {
			return mkPRResp(req, http.StatusNotFound, h, `{"message":"Not Found"}`), nil
		}
		return mkPRResp(req, http.StatusOK, h, "["+strings.Join(prefixed, ",")+"]"), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/git/refs"):
		bodyBytes, _ := io.ReadAll(req.Body)
		m.refPosts = append(m.refPosts, string(bodyBytes))
		var doc struct{ Ref string }
		_ = json.Unmarshal(bodyBytes, &doc)
		newBranch := strings.TrimPrefix(doc.Ref, "refs/heads/")
		if m.existingBranches[newBranch] {
			return mkPRResp(req, http.StatusUnprocessableEntity, h, `{"message":"Reference already exists"}`), nil
		}
		m.existingBranches[newBranch] = true
		m.branchSHAs[newBranch] = "newrefsha"
		return mkPRResp(req, http.StatusCreated, h, `{"ref":"`+doc.Ref+`","object":{"sha":"newrefsha"}}`), nil
	case method == http.MethodDelete && strings.Contains(path, "/git/refs/heads/"):
		if len(m.deleteReplies) > 0 {
			reply := m.deleteReplies[0]
			m.deleteReplies = m.deleteReplies[1:]
			return mkPRResp(req, reply.status, h, reply.body), nil
		}
		branch := strings.TrimPrefix(path, "/repos/o/r/git/refs/heads/")
		if !m.existingBranches[branch] {
			return mkPRResp(req, http.StatusUnprocessableEntity, h, `{"message":"Reference does not exist"}`), nil
		}
		delete(m.existingBranches, branch)
		return mkPRResp(req, http.StatusNoContent, h, ``), nil
	case method == http.MethodGet && strings.Contains(path, "/contents/"):
		ref := req.URL.Query().Get("ref")
		key := ref + "/" + strings.Split(path, "/contents/")[1]
		if body, ok := m.contentsFor[key]; ok {
			return mkPRResp(req, http.StatusOK, h, body), nil
		}
		return mkPRResp(req, http.StatusNotFound, h, `{}`), nil
	case method == http.MethodPut && strings.Contains(path, "/contents/"):
		bodyBytes, _ := io.ReadAll(req.Body)
		var doc struct{ Content, Branch, SHA string }
		_ = json.Unmarshal(bodyBytes, &doc)
		branch := doc.Branch
		if branch == "" {
			branch = m.defaultBranch
		}
		filePath := strings.Split(path, "/contents/")[1]
		m.contentPuts = append(m.contentPuts, mockFilePut{branch: branch, path: filePath, sha: doc.SHA})
		m.contentsFor[branch+"/"+filePath] = `{"sha":"sha-` + strconv.Itoa(len(m.contentPuts)) +
			`","content":"` + doc.Content + `","encoding":"base64"}`
		return mkPRResp(req, http.StatusCreated, h, `{"content":{"sha":"abc"}}`), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/pulls"):
		return m.createPull(req, h), nil
	case method == http.MethodGet && strings.HasSuffix(path, "/pulls"):
		query := req.URL.Query()
		found := []map[string]any{}
		for _, pull := range m.pulls {
			if "o:"+pull.head == query.Get("head") && pull.base == query.Get("base") && pull.open && query.Get("state") == "open" {
				found = append(found, map[string]any{"number": pull.number, "html_url": pullURL(pull.number)})
			}
		}
		body, _ := json.Marshal(found)
		return mkPRResp(req, http.StatusOK, h, string(body)), nil
	case method == http.MethodPut && strings.Contains(path, "/pulls/") && strings.HasSuffix(path, "/merge"):
		if m.mergeStatus == http.StatusOK {
			number, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path, "/repos/o/r/pulls/"), "/merge"))
			for idx := range m.pulls {
				if m.pulls[idx].number == number {
					m.pulls[idx].open = false
				}
			}
		}
		return mkPRResp(req, m.mergeStatus, h, `{"merged":true,"sha":"mergedsha"}`), nil
	}
	return mkPRResp(req, http.StatusNotFound, h, `{}`), nil
}

// createPull serves POST /pulls: a queued reply first, then 422 when an
// open pull request already proposes the same head, else a new one.
func (m *prRESTMock) createPull(req *http.Request, h http.Header) *http.Response {
	if len(m.pullReplies) > 0 {
		reply := m.pullReplies[0]
		m.pullReplies = m.pullReplies[1:]
		return mkPRResp(req, reply.status, h, reply.body)
	}
	bodyBytes, _ := io.ReadAll(req.Body)
	var doc struct{ Head, Base string }
	_ = json.Unmarshal(bodyBytes, &doc)
	for _, pull := range m.pulls {
		if pull.head == doc.Head && pull.base == doc.Base && pull.open {
			return mkPRResp(req, http.StatusUnprocessableEntity, h,
				`{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"A pull request already exists for o:`+doc.Head+`."}]}`)
		}
	}
	number := m.prNumber + len(m.pulls)
	m.pulls = append(m.pulls, mockPull{number: number, head: doc.Head, base: doc.Base, open: true})
	body, _ := json.Marshal(map[string]any{"number": number, "html_url": pullURL(number)})
	return mkPRResp(req, http.StatusCreated, h, string(body))
}

func mkPRResp(req *http.Request, status int, h http.Header, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func newRESTPR(t *testing.T, mock http.RoundTripper) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mock, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return rest
}

func TestCommitter_PullRequest_NoMergeMethod(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	c := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch: "main", RunID: "12345",
		Filename: "github-metrics.svg",
		Message:  "Auto-generated metrics for run #12345",
		Author:   CommitterAuthor{Name: "metrics", Email: "m@x"},
		Action:   "pull-request",
		Body:     []byte(`<svg></svg>`),
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if c.PRNumber != 42 {
		t.Errorf("PRNumber = %d, want 42", c.PRNumber)
	}
	if !strings.Contains(c.MetricsURL, "/pull/42") {
		t.Errorf("MetricsURL should be PR URL; got %q", c.MetricsURL)
	}
	// Verify the create-PR call happened.
	found := false
	for _, call := range mock.calls {
		if call == "POST /repos/o/r/pulls" {
			found = true
		}
	}
	if !found {
		t.Errorf("POST /pulls missing; calls=%v", mock.calls)
	}
}

func TestCommitter_PullRequest_DefaultBaseBranch(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	c := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		RunID:    "12345",
		Filename: "github-metrics.svg",
		Message:  "metrics",
		Author:   CommitterAuthor{Name: "metrics", Email: "m@x"},
		Action:   "pull-request",
		Body:     []byte(`<svg></svg>`),
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if c.PRNumber != 42 {
		t.Errorf("PRNumber = %d, want 42", c.PRNumber)
	}
}

func TestCommitter_PullRequest_DataChangedSkips(t *testing.T) {
	t.Parallel()
	const body = `<svg><text>same</text><g data-section="metadata">new</g></svg>`
	const existing = `<svg><text>same</text><g data-section="metadata">old</g></svg>`
	mock := newPRRESTMock()
	mock.contentsFor["main/github-metrics.svg"] = `{"content":` + strconv.Quote(b64(existing)) + `,"encoding":"base64"}`
	c := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:    "main",
		RunID:     "12345",
		Filename:  "github-metrics.svg",
		Message:   "metrics",
		Author:    CommitterAuthor{Name: "metrics", Email: "m@x"},
		Action:    "pull-request",
		Condition: "data-changed",
		Format:    "svg",
		Body:      []byte(body),
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !c.Skipped {
		t.Fatalf("expected skipped pull request on identical content")
	}
	for _, call := range mock.calls {
		if strings.HasPrefix(call, "POST /repos/o/r/pulls") || strings.HasPrefix(call, "POST /repos/o/r/git/refs") {
			t.Fatalf("PR side effects should not run on skip; calls=%v", mock.calls)
		}
	}
}

func TestCommitter_PullRequestMerge_CallsMerge(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"pull-request-merge", "pull-request-squash", "pull-request-rebase"} {
		t.Run(action, func(t *testing.T) {
			mock := newPRRESTMock()
			c := &Committer{
				REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
				RepoOwner: "o", RepoName: "r",
				Branch: "main", RunID: "12345",
				Filename: "x.svg", Message: "metrics",
				Author: CommitterAuthor{Name: "m", Email: "m@x"},
				Action: action,
				Body:   []byte(`<svg></svg>`),
			}
			if err := c.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			merged := false
			for _, call := range mock.calls {
				if strings.HasPrefix(call, "PUT") && strings.HasSuffix(call, "/merge") {
					merged = true
				}
			}
			if !merged {
				t.Errorf("expected PUT /pulls/N/merge for %s; calls=%v", action, mock.calls)
			}
		})
	}
}

func TestCommitter_PullRequest_MissingRunID(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	c := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:   "main",
		Filename: "x.svg", Message: "metrics",
		Author: CommitterAuthor{Name: "m", Email: "m@x"},
		Action: "pull-request",
		Body:   []byte(`<svg></svg>`),
	}
	err := c.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "GITHUB_RUN_ID") {
		t.Errorf("expected GITHUB_RUN_ID error; got %v", err)
	}
}

func TestCommitter_DataChanged_SkipsCommit(t *testing.T) {
	t.Parallel()
	// Configure the contents endpoint so the GET /contents/... returns
	// a base64-encoded body that differs from the new render only in
	// its metadata footer. The committer should observe Equal=true and
	// skip the PUT.
	const body = `<svg><text>same</text><g data-section="metadata">new</g></svg>`
	const existing = `<svg><text>same</text><g data-section="metadata">old</g></svg>`
	mock := newPRRESTMock()
	mock.contentsFor["main/github-metrics.svg"] = `{"content":` + strconv.Quote(b64(existing)) + `,"encoding":"base64"}`

	c := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:    "main",
		Filename:  "github-metrics.svg",
		Message:   "metrics",
		Author:    CommitterAuthor{Name: "m", Email: "m@x"},
		Action:    "commit",
		Condition: "data-changed",
		Format:    "svg",
		Body:      []byte(body),
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !c.Skipped {
		t.Errorf("expected Skipped=true on identical body")
	}
	for _, call := range mock.calls {
		if strings.HasPrefix(call, "PUT") && strings.Contains(call, "/contents/") {
			t.Errorf("PUT /contents must not run on data-changed match; calls=%v", mock.calls)
		}
	}
}

// TestCommitter_DataChangedOnlyForSVG verifies data-changed does not
// compare a non-SVG output, as upstream: a PNG whose data matches by
// the SVG hash is still committed, with no error.
func TestCommitter_DataChangedOnlyForSVG(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.contentsFor["main/github-metrics.png"] = `{"content":"` + b64("old png") + `","encoding":"base64"}`
	committer := &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:    "main",
		Filename:  "github-metrics.png",
		Message:   "metrics",
		Author:    CommitterAuthor{Name: "m", Email: "m@x"},
		Action:    "commit",
		Condition: "data-changed",
		Format:    "png",
		Body:      []byte("new png"),
	}
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if committer.Skipped || !slices.ContainsFunc(mock.calls, func(call string) bool {
		return strings.HasPrefix(call, "PUT /repos/o/r/contents/")
	}) {
		t.Errorf("Skipped = %v, calls = %v; want the PNG committed", committer.Skipped, mock.calls)
	}
}

// TestCommitter_IdenticalBytesSkip verifies an output identical to the
// file already in the branch is not committed, whatever the condition,
// and that a pull request then creates no head branch.
func TestCommitter_IdenticalBytesSkip(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"commit", "pull-request"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			mock := newPRRESTMock()
			mock.contentsFor["main/github-metrics.json"] = `{"sha":"prev","content":"` + b64(`{"a":1}`) + `","encoding":"base64"}`
			committer := &Committer{
				REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: 0, Delay: 0},
				RepoOwner: "o", RepoName: "r",
				Branch:    "main",
				RunID:     "12345",
				Filename:  "github-metrics.json",
				Message:   "metrics",
				Author:    CommitterAuthor{Name: "m", Email: "m@x"},
				Action:    action,
				Condition: "always",
				Format:    "json",
				Body:      []byte(`{"a":1}`),
			}
			if err := committer.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !committer.Skipped {
				t.Errorf("Skipped = false, want true for identical bytes")
			}
			for _, call := range mock.calls {
				if strings.HasPrefix(call, "PUT ") || strings.HasPrefix(call, "POST ") {
					t.Errorf("unexpected write %q; calls = %v", call, mock.calls)
				}
			}
		})
	}
}

// dropFirstContentsRead fails each contents read's first attempt with
// a connection error, then passes requests to next.
type dropFirstContentsRead struct {
	mu   sync.Mutex
	next http.RoundTripper
	seen map[string]bool
}

func (d *dropFirstContentsRead) RoundTrip(req *http.Request) (*http.Response, error) {
	d.mu.Lock()
	key := req.URL.String()
	first := req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/contents/") && !d.seen[key]
	d.seen[key] = true
	d.mu.Unlock()
	if first {
		return nil, errors.New("connection reset")
	}
	return d.next.RoundTrip(req)
}

// TestCommitter_RetriesContentsReads verifies every contents read, in
// commit mode and in both pull-request lookups, is retried under
// retries_output_action, as the writes are.
func TestCommitter_RetriesContentsReads(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"commit", "pull-request"} {
		for _, retries := range []int{0, 1} {
			transport := &dropFirstContentsRead{next: newPRRESTMock(), seen: map[string]bool{}}
			committer := &Committer{
				REST: newRESTPR(t, transport), Policy: RetryPolicy{Retries: retries, Delay: 0},
				RepoOwner: "o", RepoName: "r",
				Branch: "main", RunID: "7",
				Filename: "github-metrics.svg",
				Message:  "metrics",
				Author:   CommitterAuthor{Name: "m", Email: "m@x"},
				Action:   action,
				Body:     []byte(sampleSVG),
			}
			err := committer.Run(context.Background())
			if retries == 0 && err == nil {
				t.Errorf("%s, no retries: Run succeeded, want the dropped read's error", action)
			}
			if retries == 1 && err != nil {
				t.Errorf("%s, 1 retry: Run: %v", action, err)
			}
		}
	}
}
