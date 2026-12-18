// Package sourcecode holds what the plugins that read repository
// source share.
package sourcecode

import (
	"context"
	"errors"
	"fmt"
	"io"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
)

// ErrOffline is the error every clone of [OfflineHistoryClone] fails
// with.
var ErrOffline = errors.New("sourcecode: offline: run on mocked data")

// HistoryClone makes a bare clone of the default branch with its full history,
// which the languages indepth analysis walks commit by commit. That
// analysis reads only the object store, so writing a working tree would
// be wasted I/O. It also means no path is ever written, so names a
// filesystem would refuse (aux.rs, docs/con.rst, which go-git rejects
// on every OS) do not fail the clone. A single-branch clone stores no
// other branch and, in go-git, no tag, so with refs every branch and tag
// is fetched afterwards, with what it points to. HEAD stays on the
// default branch, which is still the one analyzed.
func HistoryClone(ctx context.Context, dst, url string, refs bool) (string, error) {
	repo, err := gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{
		URL:               url,
		SingleBranch:      true,
		Tags:              gogit.NoTags,
		ShallowSubmodules: true,
		NoCheckout:        true,
		Progress:          io.Discard,
	})
	if err != nil {
		return "", err
	}
	if refs {
		err = repo.FetchContext(ctx, &gogit.FetchOptions{
			RefSpecs: []gitconfig.RefSpec{"+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"},
			Tags:     gogit.NoTags,
			Progress: io.Discard,
		})
		if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
			return "", fmt.Errorf("fetch branches and tags: %w", err)
		}
	}
	return dst, nil
}

// OfflineHistoryClone is the HistoryClone of a run on mocked data. It
// never reaches the network: every clone fails with [ErrOffline].
func OfflineHistoryClone(context.Context, string, string, bool) (string, error) {
	return "", ErrOffline
}
