package plugins

import (
	"errors"
	"strings"
)

// PrivateRepoLabel stands in for the name of a private repository in
// messages while repositories_private hides the names.
const PrivateRepoLabel = "private repository"

// PrivateCommitLabel stands in for the SHA of a commit of a private
// repository in messages while repositories_private hides the names.
const PrivateCommitLabel = "private commit"

// HiddenRepository is what plugins get of a private repository while
// repositories_private is hide or exclude: the provider removes its
// name, owner, description and URL where it fetches them, so no plugin
// can show or log them. Nothing here may reach the output either.
type HiddenRepository struct {
	// ID is GitHub's ID of the repository in decimal, which REST paths
	// take in place of its name.
	ID string
	// SkippedBy lists the inputs inheriting repositories_skipped whose
	// list names the repository, as pluginutil.SkippedBy gives them.
	SkippedBy []string
}

// RESTPath returns the REST API path of the repository,
// /repositories/{id}.
func (h *HiddenRepository) RESTPath() string {
	return "/repositories/" + h.ID
}

// Error returns err, from a request to a path under RESTPath, with that
// path worded as /repos/private repository, so the message gives
// neither the name nor the ID. Each of shas, the commits the request
// names, is worded as PrivateCommitLabel in full and as ShortSHA, since
// the SHA of a private commit is as private as the name of its
// repository.
func (h *HiddenRepository) Error(err error, shas ...string) error {
	// The replacer takes the first old string that matches at a position,
	// so the full SHAs come before their abbreviations.
	pairs := []string{h.RESTPath(), "/repos/" + PrivateRepoLabel}
	var abbreviations []string
	for _, sha := range shas {
		// An empty old string would match between every two characters.
		if sha == "" {
			continue
		}
		pairs = append(pairs, sha, PrivateCommitLabel)
		abbreviations = append(abbreviations, ShortSHA(sha), PrivateCommitLabel)
	}
	return errors.New(strings.NewReplacer(append(pairs, abbreviations...)...).Replace(err.Error()))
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

// FetchError returns err, from a request about the event's repository,
// as it may be shown. While the repository is hidden, it gives neither
// the repository nor any commit the event names, as
// HiddenRepository.Error words them.
func (e Event) FetchError(err error) error {
	if e.Repo.Hidden == nil {
		return err
	}
	shas := append([]string{e.BeforeSHA, e.HeadSHA}, e.CommitSHAs...)
	return e.Repo.Hidden.Error(err, shas...)
}
