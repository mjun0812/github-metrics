package dataprovider_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

const (
	zeroSHA     = "0000000000000000000000000000000000000000"
	changesBody = `{"total_commits":3,"files":[{"filename":"main.go","additions":5,"deletions":2}]}`
)

func newPushProvider(t *testing.T, rest *mocks.RESTMux) *dataprovider.Provider {
	t.Helper()
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest))
	return dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), pc.REST, nil, dataprovider.Options{})
}

func TestPushFiles(t *testing.T) {
	t.Parallel()
	named := plugins.EventRepo{Name: "octocat/alpha"}
	files := []plugins.ChangedFile{{Filename: "main.go", Additions: 5, Deletions: 2}}
	for _, tc := range []struct {
		name        string
		push        plugins.Event
		path        string
		wantFiles   []plugins.ChangedFile
		wantCommits int
	}{
		{"range", plugins.Event{Repo: named, BeforeSHA: "aaa", HeadSHA: "bbb"}, "/repos/octocat/alpha/compare/aaa...bbb", files, 3},
		{"new branch reads its head commit", plugins.Event{Repo: named, BeforeSHA: zeroSHA, HeadSHA: "bbb"}, "/repos/octocat/alpha/commits/bbb", files, 1},
		{"hidden repository by ID", plugins.Event{Repo: plugins.EventRepo{Hidden: &plugins.HiddenRepository{ID: "42"}}, BeforeSHA: "aaa", HeadSHA: "bbb"}, "/repositories/42/compare/aaa...bbb", files, 3},
		{"no head", plugins.Event{Repo: named, BeforeSHA: "aaa"}, "", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rest := mocks.NewRESTMux(t)
			wantCalls := 0
			if tc.path != "" {
				rest.OnBody(tc.path, http.StatusOK, changesBody)
				wantCalls = 1
			}
			provider := newPushProvider(t, rest)

			var group sync.WaitGroup
			for range 4 {
				group.Go(func() {
					got, commits, err := provider.PushFiles(context.Background(), tc.push)
					if err != nil || commits != tc.wantCommits || !slices.Equal(got, tc.wantFiles) {
						t.Errorf("PushFiles = (%+v, %d, %v), want (%+v, %d)", got, commits, err, tc.wantFiles, tc.wantCommits)
					}
				})
			}
			group.Wait()

			if calls := rest.TotalCalls(); calls != wantCalls {
				t.Errorf("REST requests for four calls = %d, want %d", calls, wantCalls)
			}
		})
	}
}

func TestCommitFiles_FailureIsKept(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	provider := newPushProvider(t, rest)
	for range 2 {
		files, err := provider.CommitFiles(context.Background(), plugins.EventRepo{Name: "octocat/alpha"}, "gone")
		if err == nil || !strings.Contains(err.Error(), "status 404") || len(files) != 0 {
			t.Errorf("CommitFiles = (%+v, %v), want a status 404 error", files, err)
		}
	}
	if calls := rest.TotalCalls(); calls != 1 {
		t.Errorf("REST requests = %d, want 1", calls)
	}
}
