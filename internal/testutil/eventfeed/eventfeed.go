// Package eventfeed builds GitHub REST events feed bodies
// (/users/{login}/events, /orgs/{login}/events) for tests, encoding
// them with encoding/json so values are escaped and every test shares
// one payload shape.
package eventfeed

import (
	"encoding/json"
	"time"
)

// Event is one entry of the events feed.
type Event struct {
	Type      string    `json:"type"`
	Repo      Repo      `json:"repo"`
	CreatedAt time.Time `json:"created_at"`
	Public    bool      `json:"public"`
	Payload   *Payload  `json:"payload,omitempty"`
}

// Repo is the repository an Event happened in.
type Repo struct {
	ID   int64  `json:"id,omitempty"`
	Name string `json:"name"`
}

// Payload holds the per-type payload fields the plugins read.
type Payload struct {
	PullRequest *PullRequest `json:"pull_request,omitempty"`
	Issue       *Authored    `json:"issue,omitempty"`
	Comment     *Authored    `json:"comment,omitempty"`
	Member      *User        `json:"member,omitempty"`
	Commits     []Commit     `json:"commits,omitempty"`
	Before      string       `json:"before,omitempty"`
	Head        string       `json:"head,omitempty"`
}

// PullRequest is the pull request summary of a pull request event.
type PullRequest struct {
	Number       int    `json:"number,omitempty"`
	URL          string `json:"url,omitempty"`
	Additions    int    `json:"additions,omitempty"`
	Deletions    int    `json:"deletions,omitempty"`
	ChangedFiles int    `json:"changed_files,omitempty"`
	User         *User  `json:"user,omitempty"`
}

// User is a GitHub account reference.
type User struct {
	Login string `json:"login"`
}

// Authored is an issue or comment, reduced to its author.
type Authored struct {
	User User `json:"user"`
}

// Commit is one commit of a PushEvent.
type Commit struct {
	SHA    string        `json:"sha,omitempty"`
	Author *CommitAuthor `json:"author,omitempty"`
}

// CommitAuthor is the author of a Commit.
type CommitAuthor struct {
	Email string `json:"email"`
}

// JSON encodes e as one feed entry.
func (e Event) JSON() string {
	return encode(e)
}

// Feed encodes events as a feed page: a JSON array, "[]" when empty.
func Feed(events ...Event) string {
	if events == nil {
		events = []Event{}
	}
	return encode(events)
}

func encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("eventfeed: " + err.Error())
	}
	return string(b)
}
