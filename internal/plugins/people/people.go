// Package people owns the M4 "people" plugin. User mode fetches
// followers / following lists via GraphQL, and an organization's
// members via GraphQL membersWithRole. Repository mode fetches
// contributors / stargazers / watchers through REST repository
// endpoints so the repository template can reuse the same people
// partial with real avatar data.
package people

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "people"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &peoplePlugin{shuffle: rand.Shuffle}

func init() {
	plugins.Register(Plugin)
}

type peoplePlugin struct {
	// shuffle reorders each list when plugin_people_shuffle is set;
	// tests replace it to get a fixed order.
	shuffle func(n int, swap func(i, j int))
}

func (p *peoplePlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["people"].
//
// Counts carries the true total per type as reported by the API
// (GraphQL UserConnection.totalCount for user-mode followers/following).
// It is distinct from len(Types[t]), which is bounded by the fetched
// page (plugin_people_limit). The header label must read the total
// (#470), while the avatar list still renders the limited slice. Repo
// mode is REST-based with no totalCount concept, so its entries are
// omitted here and the partial falls back to len(list).
type Result struct {
	Skipped       bool                `json:"skipped,omitempty"`
	SkippedReason string              `json:"-"`
	Mode          string              `json:"mode,omitempty"`
	Size          int                 `json:"size,omitempty"`
	Types         map[string][]Person `json:"types"`
	Counts        map[string]int      `json:"counts,omitempty"`
	// Order lists the keys of Types in the order plugin_people_types
	// requested them; the partial renders sections in this order.
	Order []string `json:"-"`
}

// Avatar size bounds mirror assets/plugins/people/metadata.yml
// (plugin_people_size: default 28, min 8, max 64).
const (
	defaultPeopleSize = 28
	minPeopleSize     = 8
	maxPeopleSize     = 64
)

// peopleMaxPages caps repository-mode REST pagination so a repository
// with thousands of stargazers / watchers / contributors cannot spin an
// unbounded fetch loop when plugin_people_limit is very large. 10 pages
// * per_page=100 = 1000 people.
const peopleMaxPages = 10

// readPeopleSize resolves plugin_people_size, applying the metadata
// default (28) and clamping to [min 8, max 64].
func readPeopleSize(in map[string]any) int {
	size := pluginutil.ReadIntDefault(in, "plugin_people_size", defaultPeopleSize)
	if size < minPeopleSize {
		size = minPeopleSize
	}
	if size > maxPeopleSize {
		size = maxPeopleSize
	}
	return size
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Person mirrors one entry from the upstream people list.
type Person struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
}

var knownTypes = map[string]bool{
	"followers":    true,
	"following":    true,
	"contributors": true,
	"stargazers":   true,
	"watchers":     true,
	"members":      true,
}

// typeAliases maps upstream's alternative type names to the name this
// plugin uses.
var typeAliases = map[string]string{
	"followed": "following",
}

// Run dispatches per requested type. A user's followers/following and
// an organization's members hit GraphQL; repository-mode
// contributors/stargazers/watchers hit REST. Types that do not belong
// to the rendered context are dropped, and unknown types are logged and
// skipped.
func (p *peoplePlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{Skipped: true, SkippedReason: "plugin disabled", Types: map[string][]Person{}}, nil
	}
	repo := pc.Data.RepoRef()
	defaultTypes := []string{"followers", "following"}
	if repo != nil {
		defaultTypes = []string{"stargazers", "watchers"}
	}
	types := readCSVDefault(pc.Inputs, "plugin_people_types", defaultTypes)
	limit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_people_limit", 24)
	size := readPeopleSize(pc.Inputs)
	shuffle := pluginutil.ReadBool(pc.Inputs, "plugin_people_shuffle")

	isOrg := repo == nil && plugins.IsOrganization(ctx, pc.Provider, pc.Logger)

	out := make(map[string][]Person, len(types))
	counts := make(map[string]int)
	needFollowers := false
	needFollowing := false
	needMembers := false
	repoTypes := []string{}
	order := []string{}
	for _, t := range types {
		t = strings.ToLower(strings.TrimSpace(t))
		if alias, ok := typeAliases[t]; ok {
			t = alias
		}
		if !knownTypes[t] {
			if pc.Logger != nil {
				pc.Logger.Warn("people: unknown type", slog.String("type", t))
			}
			continue
		}
		// As upstream, each context keeps only its own types.
		if !typeApplies(t, repo != nil, isOrg) {
			continue
		}
		if _, dup := out[t]; dup {
			continue
		}
		if t == "followers" {
			needFollowers = true
		}
		if t == "following" {
			needFollowing = true
		}
		if t == "members" {
			needMembers = true
		}
		if isRepositoryPeopleType(t) {
			repoTypes = append(repoTypes, t)
		}
		out[t] = []Person{}
		order = append(order, t)
	}

	login := ""
	if needFollowers || needFollowing || needMembers {
		if pc.GraphQL == nil {
			return &Result{Skipped: true, SkippedReason: "GraphQL client unavailable", Types: map[string][]Person{}}, nil
		}
		login = pluginutil.LoginFromInputs(pc.Inputs)
		if login == "" {
			return &Result{Skipped: true, SkippedReason: "no login", Types: map[string][]Person{}}, nil
		}
	}

	if needFollowers || needFollowing {
		if err := fetchUserPeople(ctx, pc.GraphQL, login, limit, size, needFollowers, needFollowing, out, counts); err != nil {
			return nil, xerrors.NewRetryableError(fmt.Errorf("people: %w", err))
		}
	}

	if needMembers {
		if err := fetchMembers(ctx, pc.GraphQL, login, limit, out, counts); err != nil {
			return nil, xerrors.NewRetryableError(fmt.Errorf("people: members: %w", err))
		}
	}

	if len(repoTypes) > 0 {
		if pc.REST == nil {
			return &Result{Skipped: true, SkippedReason: "REST client unavailable", Types: map[string][]Person{}}, nil
		}
		counts["contributors"] = repo.Contributors
		counts["stargazers"] = repo.Stargazers
		counts["watchers"] = repo.Watchers
		for _, typ := range repoTypes {
			people, truncated, err := fetchRepositoryPeople(ctx, pc.REST, repo.Owner, repo.Name, typ, limit)
			if err != nil {
				return nil, xerrors.NewRetryableError(err)
			}
			if truncated {
				// Surface the degraded state (traffic/activity precedent)
				// so operators can distinguish a complete list from a
				// page-capped one.
				pc.Data.AppendError(fmt.Errorf("people: repository %s beyond %d pages unavailable (page cap reached)", typ, peopleMaxPages))
			}
			out[typ] = people
		}
	}

	if shuffle {
		for _, list := range out {
			p.shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		}
	}

	return &Result{Mode: plugins.AggregationMode(pc.Data), Size: size, Types: out, Order: order, Counts: counts}, nil
}

// fetchUserPeople pages followers and following, as upstream, until
// each has limit people or runs out; a limit of 0 fetches them all.
// GitHub rejects a page over 100 (#472).
func fetchUserPeople(ctx context.Context, gql *githubapi.GraphQL, login string, limit, size int, followers, following bool, out map[string][]Person, counts map[string]int) error {
	first := 100
	if limit > 0 && limit < first {
		first = limit
	}
	// add records a page of typ and reports whether to fetch the next.
	add := func(typ string, people []Person, total int, after *string) bool {
		if out[typ] == nil {
			out[typ] = []Person{}
		}
		out[typ] = append(out[typ], people...)
		counts[typ] = total
		return after != nil && (limit <= 0 || len(out[typ]) < limit)
	}
	var followersAfter, followingAfter *string
	for followers || following {
		resp, err := gql.UserFollowers(ctx, login, first, size, followers, followersAfter, following, followingAfter)
		if err != nil {
			return err
		}
		if resp == nil || resp.User == nil {
			return nil
		}
		if connection := resp.User.Followers; followers && connection != nil {
			followersAfter = nil
			if connection.PageInfo != nil && connection.PageInfo.HasNextPage {
				followersAfter = connection.PageInfo.EndCursor
			}
			followers = add("followers", toPeople(connection.Nodes), connection.TotalCount, followersAfter)
		} else {
			followers = false
		}
		if connection := resp.User.Following; following && connection != nil {
			followingAfter = nil
			if connection.PageInfo != nil && connection.PageInfo.HasNextPage {
				followingAfter = connection.PageInfo.EndCursor
			}
			following = add("following", toPeople(connection.Nodes), connection.TotalCount, followingAfter)
		} else {
			following = false
		}
	}
	for _, typ := range []string{"followers", "following"} {
		if limit > 0 && len(out[typ]) > limit {
			out[typ] = out[typ][:limit]
		}
	}
	return nil
}

// fetchMembers pages through an organization's members until limit is
// met, or through all of them when limit is 0, as upstream does.
func fetchMembers(ctx context.Context, gql *githubapi.GraphQL, login string, limit int, out map[string][]Person, counts map[string]int) error {
	first := 100
	if limit > 0 && limit < first {
		first = limit
	}
	var after *string
	for {
		resp, err := gql.OrganizationMembers(ctx, login, first, after)
		if err != nil {
			return err
		}
		if resp == nil || resp.Organization == nil || resp.Organization.MembersWithRole == nil {
			break
		}
		connection := resp.Organization.MembersWithRole
		if out["members"] == nil {
			out["members"] = []Person{}
		}
		out["members"] = append(out["members"], toPeople(connection.Nodes)...)
		counts["members"] = connection.TotalCount
		if connection.PageInfo == nil || !connection.PageInfo.HasNextPage || connection.PageInfo.EndCursor == nil {
			break
		}
		if limit > 0 && len(out["members"]) >= limit {
			break
		}
		after = connection.PageInfo.EndCursor
	}
	if limit > 0 && len(out["members"]) > limit {
		out["members"] = out["members"][:limit]
	}
	return nil
}

func isRepositoryPeopleType(t string) bool {
	return t == "contributors" || t == "stargazers" || t == "watchers"
}

// typeApplies reports whether a known type belongs to the rendered
// context: repository types to the repository template, members to an
// organization, followers/following to a user.
func typeApplies(typ string, repoMode, isOrg bool) bool {
	switch {
	case repoMode:
		return isRepositoryPeopleType(typ)
	case isOrg:
		return typ == "members"
	default:
		return typ == "followers" || typ == "following"
	}
}

// fetchRepositoryPeople pages through the repository-mode REST endpoint
// until the limit is met or the API is exhausted, capped at
// peopleMaxPages; truncated reports the cap-hit case (more pages
// remained unfetched).
func fetchRepositoryPeople(ctx context.Context, rest *githubapi.REST, owner, repo, typ string, limit int) (people []Person, truncated bool, err error) {
	endpoint, ok := map[string]string{
		"contributors": "contributors",
		"stargazers":   "stargazers",
		"watchers":     "subscribers",
	}[typ]
	if !ok {
		return nil, false, nil
	}
	perPage := limit
	if perPage <= 0 || perPage > 100 {
		perPage = 100
	}
	out := make([]Person, 0)
	page := 1
	morePages := false
	for p := 0; p < peopleMaxPages; p++ {
		path := fmt.Sprintf(
			"/repos/%s/%s/%s?per_page=%d&page=%d",
			url.PathEscape(owner),
			url.PathEscape(repo),
			endpoint,
			perPage,
			page,
		)
		body, resp, err := rest.Get(ctx, path, nil)
		if err != nil {
			return nil, false, fmt.Errorf("people: repository %s: %w", typ, err)
		}
		if resp == nil {
			return nil, false, fmt.Errorf("people: repository %s: nil response", typ)
		}
		if resp.StatusCode == http.StatusNotFound {
			return []Person{}, false, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, false, fmt.Errorf("people: repository %s: status %d: %s", typ, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var nodes []struct {
			Login     string `json:"login"`
			Name      string `json:"name"`
			AvatarURL string `json:"avatar_url"`
		}
		if err := json.Unmarshal(body, &nodes); err != nil {
			return nil, false, fmt.Errorf("people: repository %s: decode: %w", typ, err)
		}
		for _, n := range nodes {
			if n.Login == "" {
				continue
			}
			out = append(out, Person{Login: n.Login, Name: n.Name, AvatarURL: n.AvatarURL})
		}
		if limit > 0 && len(out) >= limit {
			morePages = false
			break
		}
		next := pluginutil.NextPageFromLink(resp.Header.Get("Link"))
		if next <= 0 {
			morePages = false
			break
		}
		morePages = true
		page = next
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, morePages, nil
}

// graphQLPerson is a pointer to the login/name/avatar selection
// genqlient generates for each GraphQL people connection.
type graphQLPerson[T any] interface {
	*T
	GetLogin() string
	GetName() *string
	GetAvatarUrl() string
}

// toPeople converts GraphQL connection nodes to Persons, dropping nil
// nodes.
func toPeople[T any, P graphQLPerson[T]](nodes []P) []Person {
	out := make([]Person, 0, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		name := ""
		if namePtr := node.GetName(); namePtr != nil {
			name = *namePtr
		}
		out = append(out, Person{Login: node.GetLogin(), Name: name, AvatarURL: node.GetAvatarUrl()})
	}
	return out
}

func readCSVDefault(in map[string]any, key string, def []string) []string {
	if _, ok := in[key]; !ok {
		return def
	}
	return pluginutil.ReadCSV(in, key)
}
