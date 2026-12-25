package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// TestMarshal_ProfileFields checks the company, social accounts, ORCID iD
// and organizations of a user, and that a failed organization list leaves
// only the count.
func TestMarshal_ProfileFields(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.User = &plugins.User{
		Login: "octocat", Company: "Octo University", Organizations: 5,
		SocialAccounts: []plugins.SocialAccount{{Provider: "GENERIC", DisplayName: "octo", URL: "https://example.invalid/octo"}},
	}
	for _, tc := range []struct {
		err               error
		orcid             string
		wantOrganizations string
	}{
		{nil, "https://orcid.org/0000-0002-1825-0097", `{"nodes":[{"login":"Alpha"},{"login":"beta"}],"totalCount":5}`},
		{errors.New("unavailable"), "", `{"totalCount":5}`},
	} {
		provider := dataprovidertest.FromData(data)
		provider.PublicOrganizationsFn = func(context.Context) ([]string, error) {
			return []string{"Alpha", "beta"}, tc.err
		}
		provider.CachedProfilePageFn = func() (*githubhtml.ProfilePage, bool) {
			return &githubhtml.ProfilePage{ORCID: tc.orcid}, true
		}
		raw, err := engine.MarshalWithProvider(context.Background(), data, provider)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var out struct {
			User struct {
				Company        string          `json:"company"`
				SocialAccounts json.RawMessage `json:"socialAccounts"`
				Organizations  json.RawMessage `json:"organizations"`
				ORCID          *string         `json:"orcid"`
			} `json:"user"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if tc.orcid == "" {
			if out.User.ORCID != nil {
				t.Errorf("orcid = %q, want it left out", *out.User.ORCID)
			}
		} else if out.User.ORCID == nil || *out.User.ORCID != tc.orcid {
			t.Errorf("orcid = %v, want %s", out.User.ORCID, tc.orcid)
		}
		if out.User.Company != "Octo University" {
			t.Errorf("company = %q", out.User.Company)
		}
		wantSocial := `{"nodes":[{"displayName":"octo","provider":"GENERIC","url":"https://example.invalid/octo"}],"totalCount":1}`
		if string(out.User.SocialAccounts) != wantSocial {
			t.Errorf("socialAccounts = %s, want %s", out.User.SocialAccounts, wantSocial)
		}
		if string(out.User.Organizations) != tc.wantOrganizations {
			t.Errorf("organizations = %s, want %s", out.User.Organizations, tc.wantOrganizations)
		}
	}
}
