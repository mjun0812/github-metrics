package dataprovider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const organizationsPerPage = 100

// fetchPublicOrganizations reads the logins of the organizations the
// user is publicly a member of, sorted ignoring case. It uses REST
// because GraphQL's user.organizations needs the read:org scope to list
// them and, with it, includes private memberships without marking them.
func (p *Provider) fetchPublicOrganizations(ctx context.Context) ([]string, error) {
	if p.login == "" {
		return nil, errors.New("dataprovider: empty login")
	}
	logins := []string{}
	for page := 1; ; page++ {
		path := fmt.Sprintf("/users/%s/orgs?per_page=%d&page=%d", url.PathEscape(p.login), organizationsPerPage, page)
		body, resp, err := p.rest.Get(ctx, path, nil)
		if err != nil {
			return nil, fmt.Errorf("dataprovider: organizations: %w", err)
		}
		if resp == nil {
			return nil, errors.New("dataprovider: organizations: nil response")
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("dataprovider: organizations: status %d", resp.StatusCode)
		}
		var batch []struct {
			Login string `json:"login"`
		}
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, fmt.Errorf("dataprovider: decode organizations: %w", err)
		}
		for _, organization := range batch {
			logins = append(logins, organization.Login)
		}
		if len(batch) < organizationsPerPage {
			break
		}
	}
	slices.SortFunc(logins, func(left, right string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(left), strings.ToLower(right)), cmp.Compare(left, right))
	})
	return logins, nil
}
