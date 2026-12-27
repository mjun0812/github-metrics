package dataprovider

import (
	"context"
	"errors"

	"github.com/mjun0812/github-metrics/internal/githubhtml"
)

// errEmptyLogin reports a fetch of a github.com page without a login.
var errEmptyLogin = errors.New("dataprovider: empty login")

// ProfilePage implements plugins.Provider.
func (p *Provider) ProfilePage(ctx context.Context) (*githubhtml.ProfilePage, error) {
	value, err := p.memoize(ctx, keyProfilePage, func(ctx context.Context) (any, error) {
		if p.login == "" {
			return nil, errEmptyLogin
		}
		return p.html.ProfilePage(ctx, p.login)
	})
	if err != nil {
		return nil, err
	}
	return value.(*githubhtml.ProfilePage), nil
}

// CachedProfilePage implements plugins.Provider.
func (p *Provider) CachedProfilePage() (*githubhtml.ProfilePage, bool) {
	cached, ok := p.cache.Load(keyProfilePage)
	if !ok {
		return nil, false
	}
	r := cached.(*result)
	page, ok := r.value.(*githubhtml.ProfilePage)
	if r.err != nil || !ok || page == nil {
		return nil, false
	}
	return page, true
}

// AdvisoryCredits implements plugins.Provider.
func (p *Provider) AdvisoryCredits(ctx context.Context) (*githubhtml.AdvisoryCredits, error) {
	value, err := p.memoize(ctx, keyAdvisories, func(ctx context.Context) (any, error) {
		if p.login == "" {
			return nil, errEmptyLogin
		}
		return p.html.AdvisoryCredits(ctx, p.login)
	})
	credits, _ := value.(*githubhtml.AdvisoryCredits)
	return credits, err
}

// StarredTopics implements plugins.Provider.
func (p *Provider) StarredTopics(ctx context.Context, sort string) ([]githubhtml.Topic, error) {
	value, err := p.memoize(ctx, keyTopics+sort, func(ctx context.Context) (any, error) {
		if p.login == "" {
			return nil, errEmptyLogin
		}
		return p.html.StarredTopics(ctx, p.login, sort)
	})
	if err != nil {
		return nil, err
	}
	return value.([]githubhtml.Topic), nil
}
