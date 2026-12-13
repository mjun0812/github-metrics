package plugins_test

import (
	"errors"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

func TestShortSHA(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"12345678", "1234567"},
		{"1234567", "1234567"},
		{"abc", "abc"},
		{"", ""},
	} {
		if got := plugins.ShortSHA(tc.in); got != tc.want {
			t.Errorf("ShortSHA(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHiddenRepository_Error(t *testing.T) {
	t.Parallel()
	hidden := &plugins.HiddenRepository{ID: "42"}
	const (
		first  = "c0ffee1000000000000000000000000000000000"
		second = "bad1dea000000000000000000000000000000000"
	)
	for _, tc := range []struct {
		name string
		err  string
		shas []string
		want string
	}{
		{
			name: "path only",
			err:  "httpx: GET https://api.github.com/repositories/42/traffic/views: status 403",
			want: "httpx: GET https://api.github.com/repos/private repository/traffic/views: status 403",
		},
		{
			name: "commit in the path and in the transport error",
			err:  `httpx: GET https://api.github.com/repositories/42/commits/` + first + `: Get "https://api.github.com/repositories/42/commits/` + first + `": connection reset by peer`,
			shas: []string{first},
			want: `httpx: GET https://api.github.com/repos/private repository/commits/private commit: Get "https://api.github.com/repos/private repository/commits/private commit": connection reset by peer`,
		},
		{
			name: "compare range and abbreviations",
			err:  "push (" + plugins.ShortSHA(first) + ".." + plugins.ShortSHA(second) + "): /repositories/42/compare/" + first + "..." + second,
			shas: []string{first, second},
			want: "push (private commit..private commit): /repos/private repository/compare/private commit...private commit",
		},
		{
			name: "empty SHAs match nothing",
			err:  "status 404",
			shas: []string{"", ""},
			want: "status 404",
		},
		{
			name: "a SHA the message does not name",
			err:  "status 404",
			shas: []string{first},
			want: "status 404",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := hidden.Error(errors.New(tc.err), tc.shas...).Error(); got != tc.want {
				t.Errorf("Error() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEvent_FetchError(t *testing.T) {
	t.Parallel()
	const (
		commit = "c0ffee1000000000000000000000000000000000"
		before = "bad1dea000000000000000000000000000000000"
		head   = "decade5000000000000000000000000000000000"
	)
	cause := errors.New("/repositories/42/commits/" + commit + " /compare/" + before + "..." + head)
	event := plugins.Event{CommitSHAs: []string{commit}, BeforeSHA: before, HeadSHA: head}

	if got := event.FetchError(cause); got != cause {
		t.Errorf("FetchError of a public repository = %v, want the error unchanged", got)
	}

	event.Repo.Hidden = &plugins.HiddenRepository{ID: "42"}
	want := "/repos/private repository/commits/private commit /compare/private commit...private commit"
	if got := event.FetchError(cause).Error(); got != want {
		t.Errorf("FetchError of a hidden repository = %q, want %q", got, want)
	}

	// A push the feed gives no SHAs for leaves nothing to hide, and the
	// empty SHAs must not rewrite the message.
	event.CommitSHAs, event.BeforeSHA, event.HeadSHA = nil, "", ""
	if got := event.FetchError(errors.New("status 404")).Error(); got != "status 404" {
		t.Errorf("FetchError without SHAs = %q, want status 404", got)
	}
}
