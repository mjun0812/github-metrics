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
// touch (repo lookup, ref CRUD, contents PUT, pulls POST, merge PUT).
// It records every method+path for ordering assertions.
type prRESTMock struct {
	mu               sync.Mutex
	defaultBranch    string
	branchSHAs       map[string]string // baseBranch → tip SHA
	existingBranches map[string]bool   // refs/heads/<branch> existence
	contentsFor      map[string]string // "branch/path" → base64 body for GET /contents/...
	prNumber         int
	prURL            string
	mergeStatus      int
	calls            []string // "METHOD path" history
}

func newPRRESTMock() *prRESTMock {
	return &prRESTMock{
		defaultBranch:    "main",
		branchSHAs:       map[string]string{"main": "tipsha"},
		existingBranches: map[string]bool{"main": true},
		contentsFor:      map[string]string{},
		prNumber:         42,
		prURL:            "https://github.com/o/r/pull/42",
		mergeStatus:      http.StatusOK,
	}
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
	case method == http.MethodGet && strings.Contains(path, "/git/refs/heads/"):
		branch := strings.TrimPrefix(path, "/repos/o/r/git/refs/heads/")
		if !m.existingBranches[branch] {
			return mkPRResp(req, http.StatusNotFound, h, `{}`), nil
		}
		sha := m.branchSHAs[branch]
		if sha == "" {
			sha = "deadbeef"
		}
		return mkPRResp(req, http.StatusOK, h, `{"object":{"sha":"`+sha+`"}}`), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/git/refs"):
		bodyBytes, _ := io.ReadAll(req.Body)
		var doc struct{ Ref string }
		_ = json.Unmarshal(bodyBytes, &doc)
		newBranch := strings.TrimPrefix(doc.Ref, "refs/heads/")
		m.existingBranches[newBranch] = true
		m.branchSHAs[newBranch] = "newrefsha"
		return mkPRResp(req, http.StatusCreated, h, `{"ref":"`+doc.Ref+`","object":{"sha":"newrefsha"}}`), nil
	case method == http.MethodGet && strings.Contains(path, "/contents/"):
		ref := req.URL.Query().Get("ref")
		key := ref + "/" + strings.Split(path, "/contents/")[1]
		if body, ok := m.contentsFor[key]; ok {
			return mkPRResp(req, http.StatusOK, h, body), nil
		}
		return mkPRResp(req, http.StatusNotFound, h, `{}`), nil
	case method == http.MethodPut && strings.Contains(path, "/contents/"):
		return mkPRResp(req, http.StatusCreated, h, `{"content":{"sha":"abc"}}`), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/pulls"):
		body, _ := json.Marshal(map[string]any{
			"number":   m.prNumber,
			"html_url": m.prURL,
		})
		return mkPRResp(req, http.StatusCreated, h, string(body)), nil
	case method == http.MethodPut && strings.Contains(path, "/pulls/") && strings.HasSuffix(path, "/merge"):
		return mkPRResp(req, m.mergeStatus, h, `{"merged":true,"sha":"mergedsha"}`), nil
	}
	return mkPRResp(req, http.StatusNotFound, h, `{}`), nil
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
