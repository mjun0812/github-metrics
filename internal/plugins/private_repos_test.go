package plugins_test

import (
	"bytes"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

func TestRepository_Redact(t *testing.T) {
	t.Parallel()
	private := privacy.New(privacy.GitHubID)
	public := plugins.Repository{NameWithOwner: "alice/site", URL: "https://github.com/alice/site", Description: "site", Visibility: "PUBLIC", DatabaseID: "1"}
	if got := public.Redact(private); !reflect.DeepEqual(got, public) {
		t.Errorf("public Redact = %+v, want it unchanged", got)
	}
	secret := plugins.Repository{NameWithOwner: "alice/payroll", URL: "https://ghe.example/alice/payroll", Description: "pay", Visibility: "private", DatabaseID: "42"}
	got := secret.Redact(private)
	if got.NameWithOwner != "(private 42)" || got.URL != "" || got.Description != "" || got.DatabaseID != "42" {
		t.Errorf("private Redact = %+v", got)
	}
	if url := private.CloneURL("(private 42)"); url != "https://ghe.example/alice/payroll.git" {
		t.Errorf("CloneURL = %q", url)
	}
	if shown := secret.Redact(privacy.New(privacy.Slug)); !reflect.DeepEqual(shown, secret) {
		t.Errorf("Redact under slug = %+v, want it unchanged", shown)
	}
}

func TestRepository_RESTPath(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		repo plugins.Repository
		want string
	}{
		{plugins.Repository{NameWithOwner: "alice/site"}, "/repos/alice/site"},
		{plugins.Repository{NameWithOwner: "(private 42)", DatabaseID: "42"}, "/repositories/42"},
		{plugins.Repository{NameWithOwner: "(private)"}, ""},
	} {
		if got := test.repo.RESTPath(); got != test.want {
			t.Errorf("RESTPath(%q) = %q, want %q", test.repo.NameWithOwner, got, test.want)
		}
	}
}

func TestRepo_NameWithOwnerAndRESTPath(t *testing.T) {
	t.Parallel()
	public := &plugins.Repo{Owner: "alice", Name: "site", DatabaseID: "1"}
	if public.NameWithOwner() != "alice/site" || public.RESTPath() != "/repos/alice/site" {
		t.Errorf("public: %q %q", public.NameWithOwner(), public.RESTPath())
	}
	secret := &plugins.Repo{Owner: "alice", Name: "(private 42)", DatabaseID: "42"}
	if secret.NameWithOwner() != "(private 42)" || secret.RESTPath() != "/repositories/42" {
		t.Errorf("private: %q %q", secret.NameWithOwner(), secret.RESTPath())
	}
}

func TestEventRepo_Redact(t *testing.T) {
	t.Parallel()
	private := privacy.New(privacy.GitHubID)
	public := plugins.EventRepo{ID: 1, Name: "alice/site"}
	public.Redact(private, true)
	if public.Name != "alice/site" || public.RESTPath() != "/repos/alice/site" {
		t.Errorf("public: %+v %q", public, public.RESTPath())
	}
	secret := plugins.EventRepo{ID: 42, Name: "alice/payroll"}
	secret.Redact(private, false)
	if secret.Name != "(private 42)" || secret.RESTPath() != "/repositories/42" {
		t.Errorf("private: %+v %q", secret, secret.RESTPath())
	}
	if got := private.Text("alice/payroll"); got != "(private 42)" {
		t.Errorf("name not recorded: Text = %q", got)
	}
}

func TestOmitPrivate(t *testing.T) {
	t.Parallel()
	private := privacy.New(privacy.GitHubID)
	names := []string{"alice/site", "(private 42)", "(private)"}
	if got := plugins.OmitPrivateNames(private, names); !slices.Equal(got, []string{"alice/site"}) {
		t.Errorf("OmitPrivateNames = %q", got)
	}
	if got := plugins.OmitPrivate(private, names, func(name string) string { return name }); !slices.Equal(got, []string{"alice/site"}) {
		t.Errorf("OmitPrivate = %q", got)
	}
	entries := map[string]int{"alice/site": 1, "(private 42)": 2}
	if got := plugins.OmitPrivateEntries(private, entries); len(got) != 1 || got["alice/site"] != 1 {
		t.Errorf("OmitPrivateEntries = %v", got)
	}
	messages := []string{"alice/site: failed", "(private 42): failed", "clone of (private 42) failed"}
	if got := plugins.OmitPrivateMessages(private, messages); !slices.Equal(got, []string{"alice/site: failed"}) {
		t.Errorf("OmitPrivateMessages = %q", got)
	}
}

// TestOmitPrivate_UnderShow asserts private repositories are left out
// by the names the run recorded when they are shown by their slug.
func TestOmitPrivate_UnderSlug(t *testing.T) {
	t.Parallel()
	private := privacy.New(privacy.Slug)
	private.Name("alice/pay", "42", true)
	names := []string{"alice/site", "alice/pay"}
	if got := plugins.OmitPrivateNames(private, names); !slices.Equal(got, []string{"alice/site"}) {
		t.Errorf("OmitPrivateNames = %q", got)
	}
	if got := plugins.OmitPrivateMessages(private, []string{"alice/pay: failed", "alice/site: failed"}); !slices.Equal(got, []string{"alice/site: failed"}) {
		t.Errorf("OmitPrivateMessages = %q", got)
	}
}

func TestData_AppendErrorRedacts(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	private := privacy.New(privacy.GitHubID)
	data.SetPrivateRepos(private)
	private.Name("alice/payroll", "42", true)
	data.AppendError(errStatic("fetch alice/payroll: 404"))
	if got := data.Errors[0].Error(); got != "fetch (private 42): 404" {
		t.Errorf("AppendError = %q", got)
	}
}

type errStatic string

func (err errStatic) Error() string { return string(err) }

func TestWarnMissingDatabaseID(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&out, nil))
	plugins.WarnMissingDatabaseID(logger, "stars", "alice/site", "1")
	if out.Len() != 0 {
		t.Errorf("warned with an ID: %s", out.String())
	}
	plugins.WarnMissingDatabaseID(logger, "stars", "(private)", "")
	if got := out.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, `msg="stars: GitHub gave no repository ID" repo=(private)`) {
		t.Errorf("warning = %q", got)
	}
	plugins.WarnMissingDatabaseID(nil, "stars", "(private)", "")
}
