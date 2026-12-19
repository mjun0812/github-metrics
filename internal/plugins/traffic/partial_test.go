package traffic_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/traffic"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// renderTraffic is a test helper that builds a PartialContext holding the
// given Result and returns the rendered fragment.
func renderTraffic(t *testing.T, r *traffic.Result) string {
	t.Helper()
	data := plugins.NewData()
	if r != nil {
		data.SetPlugin(traffic.Name, r)
	}
	pc := &templates.PartialContext{Data: data, Now: time.Now}
	got, _, err := traffic.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return got
}

func TestPartial_Traffic_Omitted(t *testing.T) {
	t.Parallel()
	for _, result := range []*traffic.Result{nil, {Skipped: true}} {
		if got := renderTraffic(t, result); got != "" {
			t.Errorf("result %+v: expected empty fragment, got %q", result, got)
		}
	}
}

// TestPartial_Traffic_SingularView pins "1 view" (singular) on the
// aggregate line.
func TestPartial_Traffic_SingularView(t *testing.T) {
	t.Parallel()
	got := renderTraffic(t, &traffic.Result{
		Views: map[string]traffic.TrafficView{
			"octocat/alpha": {Count: 1, Uniques: 1},
		},
		Total:     traffic.TrafficView{Count: 1, Uniques: 1},
		HideEmpty: true,
	})
	if !strings.Contains(got, `>1 view (1 unique)</text>`) {
		t.Errorf("expected singular 'view'; got:\n%s", got)
	}
}

// TestPartial_Traffic_Ordering verifies descending order by count with a
// name-ascending tiebreak.
func TestPartial_Traffic_Ordering(t *testing.T) {
	t.Parallel()
	got := renderTraffic(t, &traffic.Result{
		Views: map[string]traffic.TrafficView{
			"octocat/low":   {Count: 10, Uniques: 3},
			"octocat/high":  {Count: 100, Uniques: 20},
			"octocat/mid":   {Count: 50, Uniques: 8},
			"octocat/tie-b": {Count: 50, Uniques: 5},
		},
		Total:     traffic.TrafficView{Count: 210, Uniques: 36},
		HideEmpty: true,
	})
	order := []string{"octocat/high", "octocat/mid", "octocat/tie-b", "octocat/low"}
	prev := -1
	for _, name := range order {
		idx := strings.Index(got, `>`+name+`:`)
		if idx == -1 {
			t.Fatalf("row %q not found; got:\n%s", name, got)
		}
		if idx < prev {
			t.Errorf("row %q out of order (idx %d < prev %d); got:\n%s", name, idx, prev, got)
		}
		prev = idx
	}
}

func TestPartial_Traffic_HideEmpty(t *testing.T) {
	t.Parallel()
	for _, hide := range []bool{true, false} {
		got := renderTraffic(t, &traffic.Result{
			Views: map[string]traffic.TrafficView{
				"octocat/alpha": {Count: 100, Uniques: 40},
				"octocat/zero":  {},
			},
			Total:     traffic.TrafficView{Count: 100, Uniques: 40},
			HideEmpty: hide,
		})
		if !strings.Contains(got, "octocat/alpha") || strings.Contains(got, "octocat/zero") == hide {
			t.Errorf("unexpected rows for HideEmpty=%v: %s", hide, got)
		}
		if !hide && !strings.Contains(got, ">octocat/zero: 0 views (0 unique)</text>") {
			t.Errorf("missing zero view count: %s", got)
		}
	}
}

// TestPartial_Traffic_EmptyViews renders the aggregate-only section when
// there are no per-repo rows after filtering.
func TestPartial_Traffic_EmptyViews(t *testing.T) {
	t.Parallel()
	got := renderTraffic(t, &traffic.Result{
		Views:     map[string]traffic.TrafficView{},
		Total:     traffic.TrafficView{},
		HideEmpty: true,
	})
	if !strings.Contains(got, `data-section="traffic"`) {
		t.Errorf("expected section wrapper for empty views; got:\n%s", got)
	}
	if !strings.Contains(got, `>0 views (0 unique)</text>`) {
		t.Errorf("expected aggregate-only 0 views line; got:\n%s", got)
	}
	// Header text + aggregate pill text = exactly two <text> elements.
	if n := strings.Count(got, "</text>"); n != 2 {
		t.Errorf("expected no per-repo rows (2 <text> total), got %d; got:\n%s", n, got)
	}
}
