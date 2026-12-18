//go:build heavy

package effort

import (
	"context"
	"log/slog"
	"testing"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// archivedRepository is a well-known repository GitHub has archived, so
// its default branch, and with it the counts below, cannot change.
// Its head commit is archivedHead.
const (
	archivedRepository = "mitchellh/mapstructure"
	archivedHead       = "8508981c8b6c964e6986dd8aa85490e70ce3c2e2"
)

// TestRunArchivedRepository clones a real archived repository over the
// network and pins its scc counts and both models' estimates. A
// change here after a go-enry or scc upgrade is expected: check the
// new counts against `scc` run on a checkout of archivedHead.
func TestRunArchivedRepository(t *testing.T) {
	t.Parallel()
	var head string
	clone := func(ctx context.Context, dst, url string) (string, error) {
		dir, err := sourcecode.ShallowClone(ctx, dst, url)
		if err != nil {
			return "", err
		}
		repo, err := gogit.PlainOpen(dir)
		if err != nil {
			return "", err
		}
		ref, err := repo.Head()
		if err != nil {
			return "", err
		}
		head = ref.Hash().String()
		return dir, nil
	}
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{{NameWithOwner: archivedRepository, Visibility: "public"}}
	out, err := Plugin.Run(context.Background(), &plugins.PluginContext{
		Data:   data,
		Inputs: map[string]any{"plugin_effort": true, ClonerKey: plugins.CloneFunc(clone)},
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := out.(*Result)
	if len(result.Errors) > 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	if head != archivedHead {
		t.Fatalf("head = %s, want %s: the repository is no longer archived as it was", head, archivedHead)
	}
	if len(result.Repositories) != 1 {
		t.Fatalf("repositories = %+v, want %s alone", result.Repositories, archivedRepository)
	}
	repo := result.Repositories[0]
	// scc 3.7.0 counts the same Go lines in a checkout; its README,
	// CHANGELOG, LICENSE and workflow YAML are prose, data or
	// unrecognized, so in no counted subset.
	wantLines := sourcecode.Lines{Files: 8, Code: 4982, Comment: 509, Blank: 919, Bytes: 146790}
	if repo.Lines != wantLines {
		t.Errorf("lines = %+v, want %+v", repo.Lines, wantLines)
	}
	if len(repo.Languages) != 1 || repo.Languages["Go"] != wantLines {
		t.Errorf("languages = %+v, want Go alone", repo.Languages)
	}
	assertClose(t, "COCOMO effort", repo.COCOMO.EffortMonths, 17.190250478256317)
	assertClose(t, "COCOMO schedule", repo.COCOMO.ScheduleMonths, 9.065915951020738)
	assertClose(t, "COCOMO cost", repo.COCOMO.Cost, 193514.087683827)
	assertClose(t, "SEER effort", repo.SEER.EffortMonths, 15.363926381424914)
	assertClose(t, "SEER schedule", repo.SEER.ScheduleMonths, 5.283533720498221)
	if len(result.Owners) != 1 || result.Owners[0].Name != "mitchellh" {
		t.Errorf("owners = %+v, want mitchellh", result.Owners)
	}
}
