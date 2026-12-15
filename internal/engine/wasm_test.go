package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// skippedPublisher is a plugin result that publishes nothing.
type skippedPublisher struct{}

func (skippedPublisher) Published() any { return nil }

// publisher is a plugin result that publishes a fixed value.
type publisher struct{}

func (publisher) Published() any { return map[string]any{"text": "hi"} }

func TestPluginEnvelope_AddsBioRepositoriesAndEvents(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.Account = plugins.AccountUser
	data.SetPlugin("wasmok", publisher{})
	data.SetPlugin("wasmskip", skippedPublisher{})
	data.SetPlugin("hidden", publisher{})

	mock := dataprovidertest.NewCountingMock()
	mock.UserFn = func(context.Context) (*plugins.User, error) {
		return &plugins.User{Login: "octocat", Bio: "Hello"}, nil
	}
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return []plugins.Repository{
			{NameWithOwner: "octocat/hello", Stars: 3},
			{NameWithOwner: "octocat/secret", Visibility: "PRIVATE"},
			{Hidden: &plugins.HiddenRepository{}, Visibility: "PRIVATE"},
		}, nil
	}
	mock.CachedEventsFn = func() ([]plugins.Event, bool) {
		return []plugins.Event{
			{Type: "PushEvent", Actor: "octocat", Public: true, CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
			{Type: "PushEvent", Actor: "octocat", HeadSHA: "abc123"},
		}, true
	}
	inputs := map[string]any{"plugin_wasmok": "yes", "plugin_wasmskip": "yes"}

	raw, err := engine.PluginEnvelope(context.Background(), data, mock, inputs, false)
	if err != nil {
		t.Fatalf("PluginEnvelope: %v", err)
	}
	var got struct {
		User struct {
			Bio string `json:"bio"`
		} `json:"user"`
		Repositories []map[string]any `json:"repositories"`
		Events       []map[string]any `json:"events"`
		Plugins      map[string]any   `json:"plugins"`
	}
	if decodeErr := json.Unmarshal(raw, &got); decodeErr != nil {
		t.Fatalf("decode: %v\n%s", decodeErr, raw)
	}
	if got.User.Bio != "Hello" {
		t.Errorf("user.bio = %q, want Hello", got.User.Bio)
	}
	if len(got.Repositories) != 3 || got.Repositories[0]["nameWithOwner"] != "octocat/hello" || got.Repositories[0]["stars"] != float64(3) {
		t.Errorf("repositories = %v", got.Repositories)
	}

	// A plugin that can reach the network gets no private repository.
	public, err := engine.PluginEnvelope(context.Background(), data, mock, inputs, true)
	if err != nil {
		t.Fatalf("PluginEnvelope public: %v", err)
	}
	var publicDoc struct {
		Repositories []map[string]any `json:"repositories"`
		Events       []map[string]any `json:"events"`
		Plugins      map[string]any   `json:"plugins"`
	}
	if decodeErr := json.Unmarshal(public, &publicDoc); decodeErr != nil {
		t.Fatalf("decode: %v", decodeErr)
	}
	if len(publicDoc.Repositories) != 1 || publicDoc.Repositories[0]["nameWithOwner"] != "octocat/hello" {
		t.Errorf("public repositories = %v, want octocat/hello only", publicDoc.Repositories)
	}
	if len(publicDoc.Events) != 1 || publicDoc.Events[0]["public"] != true {
		t.Errorf("public events = %v, want the public event only", publicDoc.Events)
	}
	if len(publicDoc.Plugins) != 0 {
		t.Errorf("public plugins = %v, want no built-in results", publicDoc.Plugins)
	}
	if len(got.Events) != 2 || got.Events[0]["actor"] != "octocat" || got.Events[0]["createdAt"] != "2026-01-02T03:04:05Z" {
		t.Errorf("events = %v", got.Events)
	}
	if len(got.Plugins) != 1 || got.Plugins["wasmok"] == nil {
		t.Errorf("plugins = %v, want only the enabled publisher that published a value", got.Plugins)
	}

	// The json output keeps its upstream shape: no extended fields.
	plain, err := engine.MarshalWithProvider(context.Background(), data, mock)
	if err != nil {
		t.Fatalf("MarshalWithProvider: %v", err)
	}
	var shape map[string]any
	if err := json.Unmarshal(plain, &shape); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := shape["repositories"]; ok {
		t.Error("json output gained repositories")
	}
	if user, _ := shape["user"].(map[string]any); user["bio"] != nil {
		t.Error("json output gained user.bio")
	}
}

func TestPluginEnvelope_PublicOnlyOmitsPrivateCard(t *testing.T) {
	t.Parallel()
	mock := dataprovidertest.NewCountingMock()
	// A repository card's list holds its repository without visibility.
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return []plugins.Repository{{NameWithOwner: "octocat/card"}}, nil
	}
	for _, private := range []bool{false, true} {
		data := plugins.NewData()
		data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "card", IsPrivate: private})
		data.AppendError(errors.New("contributors: /stats/contributors unavailable for octocat/card"))
		for _, publicOnly := range []bool{false, true} {
			raw, err := engine.PluginEnvelope(context.Background(), data, mock, map[string]any{}, publicOnly)
			if err != nil {
				t.Fatalf("PluginEnvelope: %v", err)
			}
			var doc struct {
				Repo         map[string]any      `json:"repo"`
				Repositories []map[string]any    `json:"repositories"`
				Errors       []map[string]string `json:"errors"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if want := !private || !publicOnly; (doc.Repo != nil) != want {
				t.Errorf("private %v, publicOnly %v: repo = %v, want present %v", private, publicOnly, doc.Repo, want)
			}
			if want := !private || !publicOnly; (len(doc.Repositories) == 1) != want {
				t.Errorf("private %v, publicOnly %v: repositories = %v, want the card's present %v",
					private, publicOnly, doc.Repositories, want)
			}
			// Errors can name the repository, so a public-only envelope has none.
			if want := map[bool]int{false: 1, true: 0}[publicOnly]; len(doc.Errors) != want {
				t.Errorf("private %v, publicOnly %v: errors = %v, want %d", private, publicOnly, doc.Errors, want)
			}
		}
	}
}
