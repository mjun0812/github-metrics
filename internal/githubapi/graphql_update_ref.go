package githubapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

// updateRefMutation moves refs with the updateRefs mutation. GitHub
// applies it only when each ref still points at its beforeOid, and,
// without force, only as a fast-forward.
const updateRefMutation = `mutation UpdateRef($repositoryId: ID!, $refUpdates: [RefUpdate!]!) {
  updateRefs(input: {repositoryId: $repositoryId, refUpdates: $refUpdates}) {
    clientMutationId
  }
}`

// maxUpdateRefAnswer bounds the bytes of an updateRefs answer read.
const maxUpdateRefAnswer = 1 << 20

// RefUpdateError is a failed [GraphQL.UpdateRef]. Refused reports that
// GitHub answered with GraphQL errors, so the ref did not move.
// RateLimited reports a rate limit, by a RATE_LIMITED GraphQL error or
// HTTP 429, so the ref did not move and the update may succeed later.
// Otherwise GitHub may have applied the update. Status is the HTTP
// status of a non-200 answer, 0 otherwise.
type RefUpdateError struct {
	Refused     bool
	RateLimited bool
	Status      int
	Err         error
}

func (e *RefUpdateError) Error() string { return e.Err.Error() }

func (e *RefUpdateError) Unwrap() error { return e.Err }

// UpdateRef moves ref (such as "refs/heads/main") of the repository
// with node ID repositoryID from beforeOid to afterOid, as a
// fast-forward. GitHub refuses it when ref no longer points at
// beforeOid, so the update cannot undo a move made since beforeOid was
// read. It succeeds only on an answer that carries the updateRefs
// payload. A failure is a *[RefUpdateError].
//
// The request is sent directly, not through genqlient, whose errors
// drop the GraphQL error's type that tells a rate limit apart.
func (g *GraphQL) UpdateRef(ctx context.Context, repositoryID, ref, beforeOid, afterOid string) error {
	fail := func(format string, args ...any) *RefUpdateError {
		return &RefUpdateError{Err: fmt.Errorf("updateRefs %s: "+format, append([]any{ref}, args...)...)}
	}
	if g.httpClient == nil {
		return fail("no HTTP client")
	}
	payload, err := json.Marshal(map[string]any{
		"operationName": "UpdateRef",
		"query":         updateRefMutation,
		"variables": map[string]any{
			"repositoryId": repositoryID,
			"refUpdates": []map[string]any{{
				"name":      ref,
				"beforeOid": beforeOid,
				"afterOid":  afterOid,
				"force":     false,
			}},
		},
	})
	if err != nil {
		return fail("%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL, bytes.NewReader(payload))
	if err != nil {
		return fail("%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		// The client turns a status it gives up on into an error.
		refUpdateErr := fail("%w", err)
		var statusErr *httpx.StatusError
		var rateLimitErr *httpx.RateLimitedError
		switch {
		case errors.As(err, &rateLimitErr):
			refUpdateErr.RateLimited = true
		case errors.As(err, &statusErr):
			refUpdateErr.Status = statusErr.StatusCode
			refUpdateErr.RateLimited = statusErr.StatusCode == http.StatusTooManyRequests
		}
		return refUpdateErr
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateRefAnswer))
	if err != nil {
		return fail("read answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		refUpdateErr := fail("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		refUpdateErr.Status = resp.StatusCode
		refUpdateErr.RateLimited = resp.StatusCode == http.StatusTooManyRequests
		return refUpdateErr
	}
	var answer struct {
		Data *struct {
			UpdateRefs *struct {
				ClientMutationID *string `json:"clientMutationId"`
			} `json:"updateRefs"`
		} `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if jerr := json.Unmarshal(body, &answer); jerr != nil {
		return fail("decode answer: %w", jerr)
	}
	if len(answer.Errors) > 0 {
		messages := make([]string, 0, len(answer.Errors))
		rateLimited := false
		for _, gqlErr := range answer.Errors {
			messages = append(messages, gqlErr.Message)
			rateLimited = rateLimited || gqlErr.Type == "RATE_LIMITED"
		}
		refUpdateErr := fail("%s", strings.Join(slices.Compact(messages), "; "))
		refUpdateErr.Refused = !rateLimited
		refUpdateErr.RateLimited = rateLimited
		// The rate-limit headers, when present, carry the reset time.
		if rateLimitErr := httpx.ClassifyRateLimit(resp); rateLimited && rateLimitErr != nil {
			refUpdateErr.Err = fmt.Errorf("%w: %w", refUpdateErr.Err, rateLimitErr)
		}
		return refUpdateErr
	}
	if answer.Data == nil || answer.Data.UpdateRefs == nil {
		return fail("%w", errors.New("answer has no updateRefs payload"))
	}
	return nil
}
