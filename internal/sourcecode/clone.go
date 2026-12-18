package sourcecode

import (
	"context"
	"io"

	gogit "github.com/go-git/go-git/v5"
)

// ShallowClone makes a bare clone of the default branch's head commit
// alone into dst and returns dst. CountTree reads only that commit's
// tree from the object store, so neither history nor a working tree is
// fetched or written, and paths a filesystem would refuse (aux.rs,
// docs/con.rst) do not fail the clone.
func ShallowClone(ctx context.Context, dst, url string) (string, error) {
	_, err := gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{
		URL:          url,
		Depth:        1,
		SingleBranch: true,
		Tags:         gogit.NoTags,
		NoCheckout:   true,
		Progress:     io.Discard,
	})
	if err != nil {
		return "", err
	}
	return dst, nil
}
