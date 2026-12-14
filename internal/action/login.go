package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/mjun0812/github-metrics/internal/githubapi"
)

// errLoginUnresolved is returned when the user input is empty and
// neither the token owner nor the repository owner is known.
var errLoginUnresolved = errors.New("action: input 'user' is required: " +
	"the token owner could not be resolved and GITHUB_REPOSITORY is not set")

// resolveLogin sets inv.Login when the user input left it empty, as
// upstream does: the token owner (GET /user), or the owner of the
// repository the workflow runs in (GITHUB_REPOSITORY) when the token
// cannot read its owner, as with the workflow's GITHUB_TOKEN. Mocked
// data skips the token owner.
func resolveLogin(ctx context.Context, inv *Invocation, rest *githubapi.REST) error {
	if inv.Login != "" {
		return nil
	}
	if !inv.UseMockedData && rest != nil {
		owner, err := tokenOwner(ctx, rest)
		if err == nil {
			inv.Login = owner
			slog.Info("GitHub account", "login", owner, "source", "token owner")
			return nil
		}
		slog.Debug("token owner not resolved", "err", err)
	}
	if inv.RepoOwner == "" {
		return errLoginUnresolved
	}
	inv.Login = inv.RepoOwner
	slog.Info("GitHub account", "login", inv.RepoOwner, "source", "repository owner")
	return nil
}

// tokenOwner returns the login of the account the token belongs to.
func tokenOwner(ctx context.Context, rest *githubapi.REST) (string, error) {
	body, resp, err := rest.Get(ctx, "/user", nil)
	if err != nil {
		return "", err
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		return "", fmt.Errorf("GET /user returned status %d", status)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err = json.Unmarshal(body, &user); err != nil {
		return "", fmt.Errorf("GET /user: %w", err)
	}
	if user.Login == "" {
		return "", errors.New("GET /user: no login")
	}
	return user.Login, nil
}
