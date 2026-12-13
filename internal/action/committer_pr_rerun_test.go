package action

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	rerunHead        = "metrics-run-12345"
	rerunHeadRefPath = "/repos/o/r/git/refs/heads/" + rerunHead
)

var pullRequestActions = []string{"pull-request", "pull-request-merge", "pull-request-squash", "pull-request-rebase"}

func newRerunCommitter(t *testing.T, mock *prRESTMock, action, filename string, retries int) *Committer {
	t.Helper()
	return &Committer{
		REST: newRESTPR(t, mock), Policy: RetryPolicy{Retries: retries, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch: "main", RunID: "12345",
		Filename: filename,
		Message:  "metrics",
		Author:   CommitterAuthor{Name: "m", Email: "m@x"},
		Action:   action,
		Body:     []byte(sampleSVG),
	}
}

// TestCommitter_PullRequest_ReusesExistingHeadBranch verifies a run
// whose head branch already exists (a re-run, or a second step of the
// same run) commits onto it and opens the pull request without trying
// to create the branch again.
func TestCommitter_PullRequest_ReusesExistingHeadBranch(t *testing.T) {
	t.Parallel()
	for _, action := range pullRequestActions {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			mock := newPRRESTMock()
			mock.existingBranches[rerunHead] = true
			committer := newRerunCommitter(t, mock, action, "x.svg", 0)
			if err := committer.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(mock.refPosts) != 0 {
				t.Errorf("POST /git/refs sent %v, want none for an existing head branch", mock.refPosts)
			}
			if !slices.Contains(mock.contentPuts, mockFilePut{branch: rerunHead, path: "x.svg"}) {
				t.Errorf("contents PUTs = %+v, want x.svg committed onto %s", mock.contentPuts, rerunHead)
			}
			if committer.PRNumber != 42 || committer.MetricsURL != pullURL(42) {
				t.Errorf("PRNumber, MetricsURL = %d, %q; want 42, %q", committer.PRNumber, committer.MetricsURL, pullURL(42))
			}
		})
	}
}

// TestCommitter_PullRequest_CreatesMissingHeadBranchFromBase verifies the
// first run creates the head branch at the base branch's tip.
func TestCommitter_PullRequest_CreatesMissingHeadBranchFromBase(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	committer := newRerunCommitter(t, mock, "pull-request", "x.svg", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.refPosts) != 1 {
		t.Fatalf("POST /git/refs bodies = %v, want exactly one", mock.refPosts)
	}
	var sent struct{ Ref, SHA string }
	if err := json.Unmarshal([]byte(mock.refPosts[0]), &sent); err != nil {
		t.Fatalf("decode POST /git/refs body: %v", err)
	}
	if sent.Ref != "refs/heads/"+rerunHead || sent.SHA != "tipsha" {
		t.Errorf("POST /git/refs ref, sha = %q, %q; want %q, %q", sent.Ref, sent.SHA, "refs/heads/"+rerunHead, "tipsha")
	}
}

// TestCommitter_PullRequest_CreatesHeadBesideLongerRunBranch verifies a
// branch whose name only starts with the head branch's name, left by a
// run with a longer ID, does not count as the head branch.
func TestCommitter_PullRequest_CreatesHeadBesideLongerRunBranch(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.existingBranches[rerunHead+"6"] = true
	committer := newRerunCommitter(t, mock, "pull-request", "x.svg", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.refPosts) != 1 || !strings.Contains(mock.refPosts[0], `"refs/heads/`+rerunHead+`"`) {
		t.Errorf("POST /git/refs bodies = %v, want one creating %s", mock.refPosts, rerunHead)
	}
}

// TestCommitter_PullRequest_HeadAlreadyHoldsBody verifies a head branch
// whose file already holds the render gets no new commit, and the run
// still goes on to the pull request.
func TestCommitter_PullRequest_HeadAlreadyHoldsBody(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.existingBranches[rerunHead] = true
	mock.contentsFor[rerunHead+"/x.svg"] = `{"sha":"headsha","content":` + strconv.Quote(b64(sampleSVG)) + `,"encoding":"base64"}`
	committer := newRerunCommitter(t, mock, "pull-request", "x.svg", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.contentPuts) != 0 {
		t.Errorf("contents PUTs = %+v, want none when the head already holds the render", mock.contentPuts)
	}
	if mock.callCount("POST /repos/o/r/pulls") != 1 || committer.PRNumber != 42 {
		t.Errorf("PRNumber = %d, calls = %v; want pull request 42 opened", committer.PRNumber, mock.calls)
	}
}

// TestCommitter_PullRequest_HeadHoldsOtherContent verifies a head branch
// whose file differs is updated with that file's blob SHA.
func TestCommitter_PullRequest_HeadHoldsOtherContent(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.existingBranches[rerunHead] = true
	mock.contentsFor[rerunHead+"/x.svg"] = `{"sha":"headsha","content":` + strconv.Quote(b64("<svg>old</svg>")) + `,"encoding":"base64"}`
	committer := newRerunCommitter(t, mock, "pull-request", "x.svg", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []mockFilePut{{branch: rerunHead, path: "x.svg", sha: "headsha"}}
	if !slices.Equal(mock.contentPuts, want) {
		t.Errorf("contents PUTs = %+v, want %+v", mock.contentPuts, want)
	}
}

// TestCommitter_PullRequest_RetriesPullCreation verifies a transient
// failure creating the pull request is retried under
// retries_output_action, and fails the run without retries.
func TestCommitter_PullRequest_RetriesPullCreation(t *testing.T) {
	t.Parallel()
	for _, retries := range []int{0, 2} {
		mock := newPRRESTMock()
		mock.pullReplies = []mockReply{{status: http.StatusBadGateway, body: `{"message":"Server Error"}`}}
		committer := newRerunCommitter(t, mock, "pull-request", "x.svg", retries)
		err := committer.Run(context.Background())
		if retries == 0 {
			if err == nil || !strings.Contains(err.Error(), "create PR") {
				t.Errorf("no retries: Run err = %v, want the create PR failure", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%d retries: Run: %v", retries, err)
		}
		if committer.PRNumber != 42 || committer.MetricsURL != pullURL(42) {
			t.Errorf("PRNumber, MetricsURL = %d, %q; want 42, %q", committer.PRNumber, committer.MetricsURL, pullURL(42))
		}
	}
}

// TestCommitter_PullRequest_ReusesOpenPull verifies that when GitHub
// refuses a new pull request because one is already open for the head
// branch, the run reports and, in the merge modes, merges that one.
func TestCommitter_PullRequest_ReusesOpenPull(t *testing.T) {
	t.Parallel()
	for _, action := range pullRequestActions {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			mock := newPRRESTMock()
			mock.existingBranches[rerunHead] = true
			mock.pulls = []mockPull{
				{number: 6, head: "other-branch", base: "main", open: true},
				{number: 7, head: rerunHead, base: "main", open: true},
			}
			committer := newRerunCommitter(t, mock, action, "x.svg", 0)
			if err := committer.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if committer.PRNumber != 7 || committer.MetricsURL != pullURL(7) {
				t.Errorf("PRNumber, MetricsURL = %d, %q; want 7, %q", committer.PRNumber, committer.MetricsURL, pullURL(7))
			}
			wantMerges := 1
			if action == "pull-request" {
				wantMerges = 0
			}
			if got := mock.callCount("PUT /repos/o/r/pulls/7/merge"); got != wantMerges {
				t.Errorf("merges of pull request 7 = %d, want %d; calls = %v", got, wantMerges, mock.calls)
			}
		})
	}
}

// TestCommitter_PullRequest_AlreadyExistsWithoutOpenPull verifies the
// run fails when GitHub reports an existing pull request that the open
// pull requests of the head branch do not include.
func TestCommitter_PullRequest_AlreadyExistsWithoutOpenPull(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.pullReplies = []mockReply{{
		status: http.StatusUnprocessableEntity,
		body:   `{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"A pull request already exists for o:metrics-run-12345."}]}`,
	}}
	mock.pulls = []mockPull{{number: 7, head: rerunHead, base: "main", open: false}}
	committer := newRerunCommitter(t, mock, "pull-request-merge", "x.svg", 0)
	if err := committer.Run(context.Background()); err == nil {
		t.Fatalf("Run succeeded, want an error when no open pull request matches")
	}
	if got := mock.callCount("PUT /repos/o/r/pulls/7/merge"); got != 0 {
		t.Errorf("merges = %d, want none; calls = %v", got, mock.calls)
	}
}

// TestCommitter_PullRequest_NoCommitsBetween verifies a head branch with
// nothing to propose ends the run successfully without merging.
func TestCommitter_PullRequest_NoCommitsBetween(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.pullReplies = []mockReply{{
		status: http.StatusUnprocessableEntity,
		body:   `{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"No commits between main and metrics-run-12345"}]}`,
	}}
	committer := newRerunCommitter(t, mock, "pull-request-merge", "x.svg", 0)
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, call := range mock.calls {
		if strings.HasSuffix(call, "/merge") {
			t.Errorf("unexpected merge %q; calls = %v", call, mock.calls)
		}
	}
}

// TestCommitter_PullRequest_OtherRejectionFails verifies a pull request
// refusal other than an existing pull request or an empty diff fails the
// run.
func TestCommitter_PullRequest_OtherRejectionFails(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	mock.pullReplies = []mockReply{{
		status: http.StatusUnprocessableEntity,
		body:   `{"message":"Validation Failed","errors":[{"resource":"PullRequest","field":"base","code":"invalid"}]}`,
	}}
	committer := newRerunCommitter(t, mock, "pull-request-merge", "x.svg", 0)
	err := committer.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "create PR") {
		t.Fatalf("Run err = %v, want the create PR failure", err)
	}
}

// TestCommitter_PullRequest_DeletesHeadAfterMerge verifies a merged pull
// request's head branch is deleted once, that a branch already deleted
// (by the repository's own auto-delete) is not an error, and that any
// other refusal fails the run.
func TestCommitter_PullRequest_DeletesHeadAfterMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		action, name string
		replies      []mockReply
		wantErr      bool
	}{
		{"pull-request-merge", "deleted", nil, false},
		{"pull-request-squash", "deleted", nil, false},
		{"pull-request-rebase", "deleted", nil, false},
		{"pull-request-merge", "already_deleted", []mockReply{{status: http.StatusUnprocessableEntity, body: `{"message":"Reference does not exist"}`}}, false},
		{"pull-request-merge", "forbidden", []mockReply{{status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`}}, true},
	} {
		t.Run(tc.action+"/"+tc.name, func(t *testing.T) {
			t.Parallel()
			mock := newPRRESTMock()
			mock.deleteReplies = tc.replies
			committer := newRerunCommitter(t, mock, tc.action, "x.svg", 0)
			if err := committer.Run(context.Background()); (err != nil) != tc.wantErr {
				t.Errorf("Run err = %v, want error = %v", err, tc.wantErr)
			}
			merge := "PUT /repos/o/r/pulls/42/merge"
			remove := "DELETE " + rerunHeadRefPath
			if mock.callCount(merge) != 1 || mock.callCount(remove) != 1 || slices.Index(mock.calls, merge) > slices.Index(mock.calls, remove) {
				t.Errorf("want one merge followed by one deletion, got %v", mock.calls)
			}
		})
	}
}

// TestCommitter_PullRequest_KeepsHeadWithoutMerge verifies the head
// branch is kept when no merge happened: in pull-request mode, and when
// the merge fails.
func TestCommitter_PullRequest_KeepsHeadWithoutMerge(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"pull-request", "pull-request-merge"} {
		mock := newPRRESTMock()
		mock.mergeStatus = http.StatusMethodNotAllowed
		committer := newRerunCommitter(t, mock, action, "x.svg", 0)
		err := committer.Run(context.Background())
		if action == "pull-request" {
			if err != nil || committer.PRNumber != 42 || committer.MetricsURL != pullURL(42) {
				t.Errorf("want open pull request 42, got %d, %q, %v", committer.PRNumber, committer.MetricsURL, err)
			}
			if mock.callCount("POST /repos/o/r/pulls") != 1 || mock.callCount("PUT /repos/o/r/pulls/42/merge") != 0 {
				t.Errorf("want one pull request without merge, got %v", mock.calls)
			}
		} else if err == nil || !strings.Contains(err.Error(), "merge PR") {
			t.Errorf("%s: Run err = %v, want the merge failure", action, err)
		}
		if got := mock.callCount("DELETE " + rerunHeadRefPath); got != 0 {
			t.Errorf("%s: DELETE of the head branch sent %d times, want none; calls = %v", action, got, mock.calls)
		}
	}
}

// TestCommitter_PullRequest_StepsShareRunPull verifies two steps of one
// run, a pull-request step and then a pull-request-merge step writing
// another file, put both files on the run's head branch and open and
// merge a single pull request.
func TestCommitter_PullRequest_StepsShareRunPull(t *testing.T) {
	t.Parallel()
	mock := newPRRESTMock()
	if err := newRerunCommitter(t, mock, "pull-request", "a.svg", 0).Run(context.Background()); err != nil {
		t.Fatalf("pull-request step: %v", err)
	}
	if err := newRerunCommitter(t, mock, "pull-request-merge", "b.svg", 0).Run(context.Background()); err != nil {
		t.Fatalf("pull-request-merge step: %v", err)
	}
	for _, file := range []string{"a.svg", "b.svg"} {
		if !slices.Contains(mock.contentPuts, mockFilePut{branch: rerunHead, path: file}) {
			t.Errorf("contents PUTs = %+v, want %s committed onto %s", mock.contentPuts, file, rerunHead)
		}
	}
	if len(mock.pulls) != 1 {
		t.Fatalf("pull requests = %+v, want exactly one", mock.pulls)
	}
	if mock.pulls[0].open || mock.callCount("PUT /repos/o/r/pulls/42/merge") != 1 {
		t.Errorf("pull request 42 open = %v, calls = %v; want it merged once", mock.pulls[0].open, mock.calls)
	}
}
