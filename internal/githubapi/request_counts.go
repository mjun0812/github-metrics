package githubapi

import (
	"context"
	"sync/atomic"
)

type requestCountsKey struct{}

type requestKind uint8

const (
	restRequest requestKind = iota
	graphqlRequest
	requestKinds
)

// RequestCounts records HTTP attempts from GitHub API clients sharing a context.
type RequestCounts struct {
	attempts [requestKinds]atomic.Int64
}

// WithRequestCounts tracks GitHub API attempts made with the returned context.
func WithRequestCounts(ctx context.Context) (context.Context, *RequestCounts) {
	counts := &RequestCounts{}
	return context.WithValue(ctx, requestCountsKey{}, counts), counts
}

// Totals returns the REST and GraphQL attempt counts.
func (counts *RequestCounts) Totals() (rest, graphql int64) {
	return counts.attempts[restRequest].Load(), counts.attempts[graphqlRequest].Load()
}

func (kind requestKind) record(ctx context.Context) {
	if counts, ok := ctx.Value(requestCountsKey{}).(*RequestCounts); ok {
		counts.attempts[kind].Add(1)
	}
}
