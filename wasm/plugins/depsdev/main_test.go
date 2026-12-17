//go:build !wasip1

package main

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

// fakeDepsDev answers as api.deps.dev does for octo/widget, a project
// publishing the npm package widget (and listed by a republished copy
// and a Go case variant, which must be ignored), and octo/plain, which
// has a scorecard only. Other projects are unknown.
var fakeDepsDev = map[string]string{
	"/v3/projects/github.com%2Focto%2Fwidget": `{"scorecard":{"overallScore":7.25}}`,
	"/v3/projects/github.com%2Focto%2Fwidget:packageversions": `{"versions":[
		{"versionKey":{"system":"NPM","name":"widget","version":"1.0.0"}},
		{"versionKey":{"system":"NPM","name":"widget","version":"2.0.0"}},
		{"versionKey":{"system":"NPM","name":"@copycat/widget","version":"2.0.0"}},
		{"versionKey":{"system":"GO","name":"github.com/octo/widget","version":"v1.0.0"}},
		{"versionKey":{"system":"GO","name":"github.com/OCTO/widget","version":"v1.0.0"}}]}`,
	"/v3/systems/npm/packages/widget": `{"versions":[
		{"versionKey":{"version":"1.0.0"},"isDefault":false},
		{"versionKey":{"version":"2.0.0"},"isDefault":true}]}`,
	"/v3alpha/systems/npm/packages/widget/versions/2.0.0:dependents":                     `{"dependentCount":42}`,
	"/v3/systems/go/packages/github.com%2Focto%2Fwidget":                                 `{"versions":[{"versionKey":{"version":"v1.0.0"},"isDefault":true}]}`,
	"/v3alpha/systems/go/packages/github.com%2Focto%2Fwidget/versions/v1.0.0:dependents": `{"dependentCount":0}`,
	"/v3/projects/github.com%2Focto%2Fjs:packageversions": `{"versions":[
		{"versionKey":{"system":"GO","name":"github.com/octo/js","version":"v0.0.0-20181027022915-5f0c829d7ca7"}}]}`,
	"/v3/projects/github.com%2Focto%2Fjs":                    `{}`,
	"/v3/systems/go/packages/github.com%2Focto%2Fjs":         `{"versions":[{"versionKey":{"version":"v0.0.0-20181027022915-5f0c829d7ca7"},"isDefault":true}]}`,
	"/v3/projects/github.com%2Focto%2Fplain":                 `{"scorecard":{"overallScore":5}}`,
	"/v3/projects/github.com%2Focto%2Fplain:packageversions": `{"versions":[]}`,
}

// stubDepsDev answers HTTPGet from routes, recording the requested
// paths, and answers 404 for any other path.
func stubDepsDev(t *testing.T, routes map[string]string, status map[string]int) *[]string {
	t.Helper()
	var requested []string
	guest.StubHTTP(func(target string) (int, string, error) {
		path, ok := strings.CutPrefix(target, "https://api.deps.dev")
		if !ok {
			return 0, "", errors.New("undeclared host")
		}
		requested = append(requested, path)
		if code, ok := status[path]; ok {
			return code, "", nil
		}
		if body, ok := routes[path]; ok {
			return http.StatusOK, body, nil
		}
		return http.StatusNotFound, `{"error":"not found"}`, nil
	})
	t.Cleanup(func() { guest.StubHTTP(nil) })
	return &requested
}

func build(t *testing.T, env string, inputs guest.Inputs) (*result, error) {
	t.Helper()
	got, err := depsdev{}.Build(json.RawMessage(env), inputs)
	if err != nil || got == nil {
		return nil, err
	}
	res := got.(result)
	return &res, nil
}

const accountEnvelope = `{"repositories":[
	{"nameWithOwner":"octo/plain","stars":5},
	{"nameWithOwner":"octo/unknown","stars":50},
	{"nameWithOwner":"octo/forked","stars":500,"isFork":true},
	{"nameWithOwner":"octo/widget","stars":10}]}`

func TestBuild_Account(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	requested := stubDepsDev(t, fakeDepsDev, nil)
	res, err := build(t, accountEnvelope, guest.Inputs{})
	if err != nil || res == nil {
		t.Fatalf("Build = %v, %v", res, err)
	}
	if len(res.Repositories) != 2 || res.Repositories[0].Name != "octo/widget" || res.Repositories[1].Name != "octo/plain" {
		t.Fatalf("repositories = %+v, want octo/widget then octo/plain by stars, without the fork", res.Repositories)
	}
	widget := res.Repositories[0]
	if widget.Scorecard == nil || *widget.Scorecard != 7.25 {
		t.Errorf("scorecard = %v", widget.Scorecard)
	}
	want := []pkg{{System: "NPM", Name: "widget", Version: "2.0.0", Dependents: 42}, {System: "GO", Name: "github.com/octo/widget", Version: "v1.0.0"}}
	if len(widget.Packages) != len(want) || widget.Packages[0] != want[0] || widget.Packages[1] != want[1] {
		t.Errorf("packages = %+v, want %+v", widget.Packages, want)
	}
	for _, path := range *requested {
		if strings.Contains(path, "copycat") || strings.Contains(path, "OCTO") || strings.Contains(path, "forked") {
			t.Errorf("requested %s, which the plugin must skip", path)
		}
	}
}

func TestBuild_Inputs(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	stubDepsDev(t, fakeDepsDev, nil)
	res, err := build(t, accountEnvelope, guest.Inputs{repositoriesInput: "1", packagesInput: "1", forksInput: "yes"})
	if err != nil {
		t.Fatal(err)
	}
	if res != nil {
		t.Errorf("one repository, the unknown starred fork, gave %+v; want the section skipped", res)
	}
	res, err = build(t, accountEnvelope, guest.Inputs{repositoriesInput: "3", packagesInput: "1"})
	if err != nil || res == nil || len(res.Repositories[0].Packages) != 1 {
		t.Errorf("packages capped at 1: %+v, %v", res, err)
	}
}

func TestBuild_Repository(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	requested := stubDepsDev(t, fakeDepsDev, nil)
	res, err := build(t, `{"repo":{"name_with_owner":"octo/plain"},"repositories":[{"nameWithOwner":"octo/widget"}]}`, guest.Inputs{})
	if err != nil || res == nil || len(res.Repositories) != 1 || res.Repositories[0].Name != "octo/plain" {
		t.Fatalf("Build = %+v, %v; want the card's repository only", res, err)
	}
	if len(*requested) != 2 {
		t.Errorf("requested %v, want the project and its package versions", *requested)
	}
}

func TestBuild_GoPseudoVersion(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	stubDepsDev(t, fakeDepsDev, nil)
	if res, err := build(t, `{"repositories":[{"nameWithOwner":"octo/js"}]}`, guest.Inputs{}); res != nil || err != nil {
		t.Errorf("a Go module known only by a pseudo-version gave %+v, %v; want the section skipped", res, err)
	}
	for version, want := range map[string]bool{"v1.2.3": true, "v2.0.0-rc.1": true, "v2.34.2+incompatible": false, "v0.0.0-20181027022915-5f0c829d7ca7": false, "v1.2.4-0.20200101000000-abcdefabcdef": false} {
		if got := goRelease(version); got != want {
			t.Errorf("goRelease(%s) = %v, want %v", version, got, want)
		}
	}
}

func TestBuild_RequestBudget(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	routes := map[string]string{}
	repos := make([]string, 0, maxRepositories)
	for index := range maxRepositories {
		name := fmt.Sprintf("octo/r%d", index)
		project := "/v3/projects/github.com%2F" + strings.ReplaceAll(name, "/", "%2F")
		repos = append(repos, fmt.Sprintf(`{"nameWithOwner":%q,"stars":%d}`, name, 100-index))
		versions := make([]string, 0, 15)
		for pkgIndex := range 15 {
			versions = append(versions, fmt.Sprintf(`{"versionKey":{"system":"NPM","name":"@octo/p%d-%d"}}`, index, pkgIndex))
			routes[fmt.Sprintf("/v3/systems/npm/packages/@octo%%2Fp%d-%d", index, pkgIndex)] = `{"versions":[{"versionKey":{"version":"1.0.0"},"isDefault":true}]}`
		}
		routes[project] = `{}`
		routes[project+":packageversions"] = `{"versions":[` + strings.Join(versions, ",") + `]}`
	}
	requested := stubDepsDev(t, routes, nil)
	res, err := build(t, `{"repositories":[`+strings.Join(repos, ",")+`]}`, guest.Inputs{repositoriesInput: "30"})
	if err != nil || res == nil || !res.Partial {
		t.Fatalf("Build = %+v, %v; want a partial result", res, err)
	}
	if len(*requested) > requestBudget {
		t.Errorf("made %d requests, over the budget of %d", len(*requested), requestBudget)
	}
	if len(res.Repositories[0].Packages) != defaultPackages {
		t.Errorf("first repository has %d packages, want %d", len(res.Repositories[0].Packages), defaultPackages)
	}
}

func TestBuild_Failures(t *testing.T) { //nolint:paralleltest // guest.StubHTTP is process-wide.
	stubDepsDev(t, fakeDepsDev, map[string]int{"/v3/projects/github.com%2Focto%2Fplain": http.StatusTooManyRequests})
	res, err := build(t, accountEnvelope, guest.Inputs{})
	if err != nil || res == nil || !res.Partial || len(res.Repositories) != 1 {
		t.Errorf("429 on the second repository: %+v, %v; want the first kept and Partial set", res, err)
	}

	stubDepsDev(t, fakeDepsDev, map[string]int{"/v3/projects/github.com%2Focto%2Fwidget": http.StatusBadGateway})
	res, err = build(t, accountEnvelope, guest.Inputs{})
	if err != nil || res == nil || len(res.Repositories) != 1 || res.Repositories[0].Name != "octo/plain" {
		t.Errorf("502 on one repository: %+v, %v; want the other kept", res, err)
	}

	stubDepsDev(t, nil, map[string]int{"/v3/projects/github.com%2Focto%2Fwidget": http.StatusBadGateway})
	if _, err := build(t, `{"repositories":[{"nameWithOwner":"octo/widget"}]}`, guest.Inputs{}); err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("502 on the only repository: error %v, want it reported", err)
	}

	stubDepsDev(t, nil, nil)
	if res, err := build(t, `{}`, guest.Inputs{}); res != nil || err != nil {
		t.Errorf("no repositories: %+v, %v; want the section skipped", res, err)
	}
}

func TestPublishedFrom(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		system, name string
		want         bool
	}{
		{"GO", "github.com/octo/widget", true},
		{"GO", "github.com/octo/widget/v2", true},
		{"GO", "github.com/Octo/widget", false},
		{"GO", "github.com/octo/widgetry", false},
		{"NPM", "Widget", true},
		{"NPM", "@octo/anything", true},
		{"NPM", "@depup/widget", false},
		{"PYPI", "Widget", true},
		{"MAVEN", "io.github.octo:widget", true},
		{"MAVEN", "org.webjars.npm:widget", false},
		{"CARGO", "widget", true},
		{"CARGO", "gadget", false},
	} {
		if got := publishedFrom(tc.system, tc.name, "octo/widget"); got != tc.want {
			t.Errorf("publishedFrom(%s, %s) = %v, want %v", tc.system, tc.name, got, tc.want)
		}
	}
	if !publishedFrom("PYPI", "my__widget.-py", "octo/My-Widget-Py") {
		t.Error("PyPI names should compare normalized")
	}
}

func sampleResult() json.RawMessage {
	score := 7.34
	raw, _ := json.Marshal(result{
		Partial: true,
		Repositories: []repository{{
			Name: "octo/widget", Scorecard: &score,
			Packages: []pkg{
				{System: "NPM", Name: "widget-with-a-very-long-package-name-that-cannot-fit-in-the-card-width", Version: "2.0.0", Dependents: 133449},
				{System: "GO", Name: "github.com/octo/widget", Version: "v1.0.0", Dependents: 1},
			},
		}, {Name: "octo/plain"}},
	})
	return raw
}

func TestRenderSVG(t *testing.T) {
	t.Parallel()
	svg, height, err := depsdev{}.RenderSVG(sampleResult(), guest.Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal([]byte("<g>"+svg+"</g>"), new(struct{})); err != nil {
		t.Fatalf("SVG not well-formed: %v\n%s", err, svg)
	}
	for _, want := range []string{">Packages<", ">octo/widget<", "Scorecard 7.3/10", "133.4k dependents", "1 dependent<", "Go  github.com/octo/widget v1.0.0", "…", "stopped early"} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG lacks %q:\n%s", want, svg)
		}
	}
	// Header, two repositories, two packages and the partial note.
	if want := int(headerPitch + 2*repoPitch + 3*packagePitch + sectionBottom); height != want {
		t.Errorf("height = %d, want %d", height, want)
	}
}

func TestRenderMarkdown(t *testing.T) {
	t.Parallel()
	markdown, err := depsdev{}.RenderMarkdown(sampleResult(), guest.Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### Packages", "- **octo/widget** — Scorecard 7.3/10", "  - Go `github.com/octo/widget` v1.0.0 — 1 dependent", "- **octo/plain**\n", "_deps.dev lookups stopped early"} {
		if !strings.Contains(markdown, want) {
			t.Errorf("markdown lacks %q:\n%s", want, markdown)
		}
	}
}
