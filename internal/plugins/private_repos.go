package plugins

import (
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/privacy"
)

// PrivateRepositoriesJSON is implemented by a plugin result that keeps
// entries per repository, so the JSON output can leave out those of
// private repositories under privacy.Omit. Their names are already
// aliases (privacy.Alias), as they were redacted when fetched.
type PrivateRepositoriesJSON interface {
	// ForJSON returns the result to write to the JSON output. It does
	// not change the receiver, which other formats still render.
	ForJSON(mode privacy.Mode) any
}

// RESTPath returns the REST API path of the repository:
// /repos/{owner}/{name}, or /repositories/{id} when its name was
// redacted (privacy.Alias), or "" when it has neither.
func (repo Repository) RESTPath() string {
	if privacy.IsAlias(repo.NameWithOwner) {
		if repo.DatabaseID == "" {
			return ""
		}
		return "/repositories/" + url.PathEscape(repo.DatabaseID)
	}
	return RepoRESTPath(repo.NameWithOwner)
}

// Redact returns repo, a private one named by its alias (privacy.Alias)
// with no URL or description, which can name it, so no plugin sees its
// name. Its clone URL is recorded for the plugins that analyze its
// files.
func (repo Repository) Redact(private *privacy.Repos) Repository {
	if !strings.EqualFold(repo.Visibility, "private") {
		return repo
	}
	alias := private.Name(repo.NameWithOwner, repo.DatabaseID, true)
	if alias == repo.NameWithOwner {
		return repo
	}
	cloneURL := repo.URL
	if cloneURL == "" {
		cloneURL = "https://github.com/" + repo.NameWithOwner
	}
	private.SetCloneURL(alias, strings.TrimSuffix(cloneURL, ".git")+".git")
	repo.NameWithOwner, repo.URL, repo.Description = alias, "", ""
	return repo
}

// NameWithOwner returns owner/name, or the alias alone when the name was
// redacted (privacy.Alias).
func (repo *Repo) NameWithOwner() string {
	if privacy.IsAlias(repo.Name) {
		return repo.Name
	}
	return repo.Owner + "/" + repo.Name
}

// RESTPath returns the REST API path of the repository, as
// Repository.RESTPath does.
func (repo *Repo) RESTPath() string {
	return Repository{NameWithOwner: repo.NameWithOwner(), DatabaseID: repo.DatabaseID}.RESTPath()
}

// RepoRESTPath returns /repos/{owner}/{name} for nameWithOwner.
func RepoRESTPath(nameWithOwner string) string {
	owner, name, found := strings.Cut(nameWithOwner, "/")
	if !found {
		return "/repos/" + url.PathEscape(nameWithOwner)
	}
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Redact names the repository of an event that is not public by its
// alias (privacy.Alias), as the provider does for the repositories it
// returns, so no plugin sees its name.
func (repo *EventRepo) Redact(private *privacy.Repos, public bool) {
	if !public {
		repo.Name = private.Name(repo.Name, repo.DatabaseID(), true)
	}
}

// RESTPath returns the REST API path of the repository, as
// Repository.RESTPath does.
func (repo EventRepo) RESTPath() string {
	return Repository{NameWithOwner: repo.Name, DatabaseID: repo.DatabaseID()}.RESTPath()
}

// DatabaseID returns the repository's ID as Repository.DatabaseID holds
// it.
func (repo EventRepo) DatabaseID() string {
	return RESTDatabaseID(repo.ID)
}

// WarnMissingDatabaseID warns, on logger, when id is "": GitHub gave no
// ID for the repository, so if private it is shown as "(private)",
// which other repositories can share, and is fetched by name if at all.
// name is the repository as shown, its alias when private, so the
// warning does not name a private repository; source says where the
// repository came from.
func WarnMissingDatabaseID(logger *slog.Logger, source, name, id string) {
	if id == "" && logger != nil {
		logger.Warn(source+": GitHub gave no repository ID", "repo", name)
	}
}

// RESTDatabaseID returns the repository ID of a REST payload as
// Repository.DatabaseID holds it: "" for 0, which a payload without an
// id decodes to.
func RESTDatabaseID(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

// OmitPrivateEntries returns entries without those keyed by an alias.
func OmitPrivateEntries[V any](entries map[string]V) map[string]V {
	out := make(map[string]V, len(entries))
	for name, entry := range entries {
		if !privacy.IsAlias(name) {
			out[name] = entry
		}
	}
	return out
}

// OmitPrivate returns items without those whose name, as name gives
// it, is an alias.
func OmitPrivate[T any](items []T, name func(T) string) []T {
	if items == nil {
		return nil
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if !privacy.IsAlias(name(item)) {
			out = append(out, item)
		}
	}
	return out
}

// OmitPrivateNames returns names without the aliases.
func OmitPrivateNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if !privacy.IsAlias(name) {
			out = append(out, name)
		}
	}
	return out
}

// OmitPrivateMessages returns messages without those about a private
// repository: those that start with its alias.
func OmitPrivateMessages(messages []string) []string {
	if messages == nil {
		return nil
	}
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		if !strings.HasPrefix(message, "(private") {
			out = append(out, message)
		}
	}
	return out
}
