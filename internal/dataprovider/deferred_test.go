package dataprovider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// TestProvider_RunDeferredOrder runs the missing-data fixups before the
// refinements, each stage in queue order, also one a running fixup
// queues, and skips those whose formats leave the output out.
func TestProvider_RunDeferredOrder(t *testing.T) {
	t.Parallel()
	prov := newProviderWithOpts(t, newCountingTransport(), dataprovider.Options{})
	var ran []string
	fixup := func(name string, stage plugins.FixupStage, formats ...string) plugins.Fixup {
		return plugins.Fixup{Name: name, Stage: stage, Formats: formats, Run: func(context.Context) { ran = append(ran, name) }}
	}
	prov.Defer(fixup("refine-a", plugins.FixupRefinement))
	prov.Defer(fixup("missing-json", plugins.FixupMissingData, "json"))
	prov.Defer(plugins.Fixup{Name: "missing-b", Stage: plugins.FixupMissingData, Run: func(context.Context) {
		ran = append(ran, "missing-b")
		prov.Defer(fixup("queued-by-b", plugins.FixupMissingData))
	}})
	prov.Defer(fixup("refine-c", plugins.FixupRefinement, "svg", "png"))

	prov.RunDeferred(context.Background(), "svg")
	if got, want := strings.Join(ran, ","), "missing-b,queued-by-b,refine-a,refine-c"; got != want {
		t.Errorf("ran %s, want %s", got, want)
	}
	ran = nil
	prov.RunDeferred(context.Background(), "svg")
	if len(ran) != 0 {
		t.Errorf("second RunDeferred ran %v, want nothing", ran)
	}
}
