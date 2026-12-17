package effort

import (
	"math"
	"strings"
	"testing"
)

// The expected values below were computed apart from this code, from
// the published equations and COCOMO II.2000 constants.

func assertClose(t *testing.T, label string, got, want float64) {
	t.Helper()
	if !(math.Abs(got-want) <= 1e-6*math.Max(1, math.Abs(want))) {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

// TestCOCOMONominal asserts a nominal COCOMO II estimate of 10,000
// lines: exponent 0.91 + 0.01 * 18.97.
func TestCOCOMONominal(t *testing.T) {
	t.Parallel()
	model, err := newCOCOMO("", 1)
	if err != nil {
		t.Fatal(err)
	}
	got := model.estimate(10000, pricing{salary: 56286, overhead: 2.4})
	assertClose(t, "effort", got.EffortMonths, 36.98684867027809)
	assertClose(t, "schedule", got.ScheduleMonths, 11.566741570539959)
	assertClose(t, "staff", got.Staff, 3.197689551954905)
	assertClose(t, "cost", got.Cost, 416368.3528510546)
}

// TestCOCOMORatings asserts named scale factor ratings and the effort
// adjustment factor change the estimate, and that every factor at
// extra_high leaves the exponent at B.
func TestCOCOMORatings(t *testing.T) {
	t.Parallel()
	model, err := newCOCOMO("PREC=high, team = very high", 1.5)
	if err != nil {
		t.Fatal(err)
	}
	got := model.estimate(50000, pricing{})
	assertClose(t, "effort", got.EffortMonths, 284.787702574186)
	assertClose(t, "schedule", got.ScheduleMonths, 21.292101565261575)
	if got.Cost != 0 {
		t.Errorf("cost without salary = %v, want 0", got.Cost)
	}

	best, err := newCOCOMO("prec=extra_high,flex=extra_high,resl=extra_high,team=extra_high,pmat=extra_high", 1)
	if err != nil {
		t.Fatal(err)
	}
	got = best.estimate(10000, pricing{})
	assertClose(t, "extra_high effort", got.EffortMonths, 23.89721717522452)
	assertClose(t, "extra_high schedule", got.ScheduleMonths, 8.92489913801881)
}

// TestCOCOMOInvalidRatings asserts a malformed scale factor list is
// refused, naming the entry.
func TestCOCOMOInvalidRatings(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{"prec", "size=high", "prec=great"} {
		_, err := newCOCOMO(spec, 1)
		if err == nil || !strings.Contains(err.Error(), spec) {
			t.Errorf("newCOCOMO(%q) error = %v, want one naming the entry", spec, err)
		}
	}
}

// TestSEER asserts the Jensen-form SEER-SEM equations.
func TestSEER(t *testing.T) {
	t.Parallel()
	got := seer{cte: 10000, complexity: 15}.estimate(10000, pricing{salary: 56286, overhead: 2.4})
	assertClose(t, "effort", got.EffortMonths, 35.45012326875333)
	assertClose(t, "schedule", got.ScheduleMonths, 6.981729109832256)
	assertClose(t, "staff", got.Staff, 5.077556391987409)
	assertClose(t, "cost", got.Cost, 399069.12766100996)

	got = seer{cte: 5000, complexity: 4}.estimate(25000, pricing{})
	assertClose(t, "effort", got.EffortMonths, 144.13493207777174)
	assertClose(t, "schedule", got.ScheduleMonths, 17.312398870886565)
	assertClose(t, "staff", got.Staff, 8.32553207401873)
}

// TestEmptyEstimates asserts no code estimates nothing.
func TestEmptyEstimates(t *testing.T) {
	t.Parallel()
	model, _ := newCOCOMO("", 1)
	if got := model.estimate(0, pricing{}); got != (Estimate{}) {
		t.Errorf("COCOMO of 0 lines = %+v, want zero", got)
	}
	if got := (seer{cte: 10000, complexity: 15}).estimate(0, pricing{}); got != (Estimate{}) {
		t.Errorf("SEER of 0 lines = %+v, want zero", got)
	}
}

// TestEstimateAdd asserts a roll-up adds efforts, staff and costs and
// keeps the longest schedule.
func TestEstimateAdd(t *testing.T) {
	t.Parallel()
	total := Estimate{EffortMonths: 10, ScheduleMonths: 5, Staff: 2, Cost: 100}
	total.add(Estimate{EffortMonths: 4, ScheduleMonths: 8, Staff: 0.5, Cost: 40})
	want := Estimate{EffortMonths: 14, ScheduleMonths: 8, Staff: 2.5, Cost: 140}
	if total != want {
		t.Errorf("add = %+v, want %+v", total, want)
	}
}

// TestBasicCOCOMO asserts basic COCOMO 81 for each project type at
// 10,000 lines, and for 69,970 lines in organic mode, which Open Hub
// would put at about 17.3 person-years.
func TestBasicCOCOMO(t *testing.T) {
	t.Parallel()
	price := pricing{salary: 56286, overhead: 2.4}
	for _, tc := range []struct {
		mode             string
		sloc             int64
		effort, schedule float64
	}{
		{"organic", 10000, 26.928442903247127, 8.738165793274268},
		{"semi-detached", 10000, 39.547702156692225, 9.055917300087549},
		{"embedded", 10000, 57.05615492860008, 9.119201433458992},
		{"organic", 69970, 207.6675835025396, 18.990662613845593},
	} {
		got := basicCOCOMOModes[tc.mode].estimate(tc.sloc, price)
		assertClose(t, tc.mode+" effort", got.EffortMonths, tc.effort)
		assertClose(t, tc.mode+" schedule", got.ScheduleMonths, tc.schedule)
		assertClose(t, tc.mode+" staff", got.Staff, tc.effort/tc.schedule)
		assertClose(t, tc.mode+" cost", got.Cost, tc.effort*56286/12*2.4)
	}
	if got := basicCOCOMOModes["organic"].estimate(0, price); got != (Estimate{}) {
		t.Errorf("no code = %+v, want nothing", got)
	}
}
