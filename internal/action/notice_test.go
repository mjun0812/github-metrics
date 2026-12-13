package action

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

type releaseMock struct {
	body   string
	status int
}

func (m *releaseMock) RoundTrip(req *http.Request) (*http.Response, error) {
	status := m.status
	if status == 0 {
		status = http.StatusOK
	}
	h := http.Header{"Content-Type": []string{"application/json"}}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(m.body)),
		Request:    req,
	}, nil
}

func newRESTNotice(t *testing.T, mock http.RoundTripper) *githubapi.REST {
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

func TestCheckLatestRelease(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		reply  releaseMock
		notify bool
	}{
		{"newer", releaseMock{body: `{"tag_name":"v2.0.0","html_url":"https://github.com/mjun0812/github-metrics/releases/tag/v2.0.0"}`}, true},
		{"same", releaseMock{body: `{"tag_name":"v1.0.0"}`}, false},
		{"unavailable", releaseMock{status: http.StatusInternalServerError}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := CheckLatestRelease(context.Background(), newRESTNotice(t, &tc.reply), "mjun0812/github-metrics", "v1.0.0")
			if !tc.notify && msg != "" {
				t.Errorf("unexpected notice: %q", msg)
			}
			if tc.notify && (!strings.Contains(msg, "v1.0.0") || !strings.Contains(msg, "v2.0.0")) {
				t.Errorf("want both versions in notice: %q", msg)
			}
		})
	}
}

func TestCheckLatestRelease_NilOrEmpty(t *testing.T) {
	t.Parallel()
	// nil rest
	if CheckLatestRelease(context.Background(), nil, "x/y", "v1.0.0") != "" {
		t.Errorf("nil REST should return empty")
	}
	// empty repo
	mock := &releaseMock{body: `{"tag_name":"v2.0.0"}`}
	rest := newRESTNotice(t, mock)
	if CheckLatestRelease(context.Background(), rest, "", "v1.0.0") != "" {
		t.Errorf("empty repo should return empty")
	}
}
