package plugins

import (
	"errors"
	"strconv"
	"strings"
)

// PrivateRepoLabel stands in for the name of a private repository in
// messages while repositories_private hides the names.
const PrivateRepoLabel = "private repository"

// HiddenRepository is what plugins get of a private repository while
// repositories_private is hide or exclude: the provider removes its
// name, owner, description and URL where it fetches them, so no plugin
// can show or log them. Nothing here may reach the output either.
type HiddenRepository struct {
	// ID is GitHub's ID of the repository, which REST paths take in
	// place of its name.
	ID int64
	// SkippedBy lists the inputs inheriting repositories_skipped whose
	// list names the repository, as pluginutil.SkippedBy gives them.
	SkippedBy []string
}

// RESTPath returns the REST API path of the repository,
// /repositories/{id}.
func (h *HiddenRepository) RESTPath() string {
	return "/repositories/" + strconv.FormatInt(h.ID, 10)
}

// Error returns err, from a request to a path under RESTPath, with that
// path worded as /repos/private repository, so the message gives
// neither the name nor the ID.
func (h *HiddenRepository) Error(err error) error {
	return errors.New(strings.ReplaceAll(err.Error(), h.RESTPath(), "/repos/"+PrivateRepoLabel))
}

// Label returns the repository's name, or PrivateRepoLabel when it is
// hidden.
func (r Repository) Label() string {
	if r.Hidden != nil {
		return PrivateRepoLabel
	}
	return r.NameWithOwner
}

// CloneURL returns the HTTPS URL that clones the repository.
func (r Repository) CloneURL() string {
	if r.URL == "" {
		return "https://github.com/" + r.NameWithOwner + ".git"
	}
	return strings.TrimSuffix(r.URL, ".git") + ".git"
}

// Label returns the repository's name, or PrivateRepoLabel when it is
// hidden.
func (r EventRepo) Label() string {
	if r.Hidden != nil {
		return PrivateRepoLabel
	}
	return r.Name
}
