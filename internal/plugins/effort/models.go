package effort

import (
	"fmt"
	"math"
	"strings"
)

// Estimate is one model's estimate for a body of code.
type Estimate struct {
	// EffortMonths is the development effort in person-months.
	EffortMonths float64 `json:"effort_months"`
	// ScheduleMonths is the development time in calendar months.
	ScheduleMonths float64 `json:"schedule_months"`
	// Staff is the average team size over the schedule.
	Staff float64 `json:"staff"`
	// Cost is EffortMonths priced at the monthly salary times the
	// overhead, or 0 when no salary is set.
	Cost float64 `json:"cost"`
}

// add rolls other into estimate as another project running alongside:
// efforts, staff and costs add up, and the schedule is the longest.
func (estimate *Estimate) add(other Estimate) {
	estimate.EffortMonths += other.EffortMonths
	estimate.Staff += other.Staff
	estimate.Cost += other.Cost
	estimate.ScheduleMonths = max(estimate.ScheduleMonths, other.ScheduleMonths)
}

// pricing turns person-months into money.
type pricing struct {
	// salary is the yearly salary of one developer; 0 leaves costs out.
	salary float64
	// overhead multiplies the salary for the cost of employing one.
	overhead float64
}

func (price pricing) cost(effortMonths float64) float64 {
	return effortMonths * price.salary / 12 * price.overhead
}

// COCOMO II.2000 post-architecture constants (Boehm et al., "Software
// Cost Estimation with COCOMO II", 2000).
const (
	cocomoA = 2.94
	cocomoB = 0.91
	cocomoC = 3.67
	cocomoD = 0.28
)

// cocomoRatings orders the rating levels of a scale factor.
var cocomoRatings = []string{"very_low", "low", "nominal", "high", "very_high", "extra_high"}

// cocomoScaleFactors gives each COCOMO II.2000 scale factor's value at
// each rating of cocomoRatings.
var cocomoScaleFactors = map[string][6]float64{
	"prec": {6.20, 4.96, 3.72, 2.48, 1.24, 0}, // precedentedness
	"flex": {5.07, 4.05, 3.04, 2.03, 1.01, 0}, // development flexibility
	"resl": {7.07, 5.65, 4.24, 2.83, 1.41, 0}, // architecture / risk resolution
	"team": {5.48, 4.38, 3.29, 2.19, 1.10, 0}, // team cohesion
	"pmat": {7.80, 6.24, 4.68, 3.12, 1.56, 0}, // process maturity
}

// cocomo is a COCOMO II post-architecture model.
type cocomo struct {
	// scaleSum is the sum of the five scale factors' values.
	scaleSum float64
	// eaf is the effort adjustment factor: the product of the effort
	// multipliers, 1 when every one is nominal.
	eaf float64
}

// newCOCOMO returns the model for the scale factor ratings in spec, a
// comma-separated list of factor=rating (prec=high, team=very_high),
// every factor it does not name being nominal, and the effort
// adjustment factor eaf.
func newCOCOMO(spec string, eaf float64) (cocomo, error) {
	ratings := map[string]int{}
	for factor := range cocomoScaleFactors {
		ratings[factor] = 2
	}
	for entry := range strings.SplitSeq(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		factor, rating, found := strings.Cut(entry, "=")
		factor = strings.ToLower(strings.TrimSpace(factor))
		rating = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(rating)), " ", "_")
		if _, known := cocomoScaleFactors[factor]; !found || !known {
			return cocomo{}, fmt.Errorf("scale factor %q: want prec, flex, resl, team or pmat=<rating>", entry)
		}
		level := -1
		for index, name := range cocomoRatings {
			if name == rating {
				level = index
			}
		}
		if level < 0 {
			return cocomo{}, fmt.Errorf("scale factor %q: rating is not one of %s", entry, strings.Join(cocomoRatings, ", "))
		}
		ratings[factor] = level
	}
	model := cocomo{eaf: eaf}
	for factor, level := range ratings {
		model.scaleSum += cocomoScaleFactors[factor][level]
	}
	return model, nil
}

// estimate applies the model to sloc source lines.
//
//	E    = B + 0.01 * sum(SF)
//	PM   = A * KSLOC^E * EAF
//	F    = D + 0.2 * (E - B)
//	TDEV = C * PM^F
func (model cocomo) estimate(sloc int64, price pricing) Estimate {
	if sloc <= 0 {
		return Estimate{}
	}
	exponent := cocomoB + 0.01*model.scaleSum
	effort := cocomoA * math.Pow(float64(sloc)/1000, exponent) * model.eaf
	schedule := cocomoC * math.Pow(effort, cocomoD+0.2*(exponent-cocomoB))
	return Estimate{
		EffortMonths:   effort,
		ScheduleMonths: schedule,
		Staff:          effort / schedule,
		Cost:           price.cost(effort),
	}
}

// seer is the core of the SEER-SEM model, in the form Jensen published
// and Galorath and Evans describe ("Software Sizing, Estimation, and
// Risk Management", 2006). SEER-SEM itself is proprietary: its
// parameter knowledge bases, which derive the technology constant
// from dozens of ratings, are not public, so the effective technology
// constant is an input here.
type seer struct {
	// cte is the effective technology constant: the capability of the
	// developers and their environment. Higher means more productive.
	cte float64
	// complexity is the staffing complexity D: how fast staff can be
	// added. Higher means a shorter schedule and more effort.
	complexity float64
}

// estimate applies the model to an effective size of sloc lines.
//
//	K  = D^0.4 * (Se / Cte)^1.2    effort, person-years
//	td = D^-0.2 * (Se / Cte)^0.4   development time, years
func (model seer) estimate(sloc int64, price pricing) Estimate {
	if sloc <= 0 || model.cte <= 0 || model.complexity <= 0 {
		return Estimate{}
	}
	ratio := float64(sloc) / model.cte
	effortYears := math.Pow(model.complexity, 0.4) * math.Pow(ratio, 1.2)
	scheduleYears := math.Pow(model.complexity, -0.2) * math.Pow(ratio, 0.4)
	effort := effortYears * 12
	return Estimate{
		EffortMonths:   effort,
		ScheduleMonths: scheduleYears * 12,
		Staff:          effortYears / scheduleYears,
		Cost:           price.cost(effort),
	}
}

// basicCOCOMO is the basic model of COCOMO 81 (Boehm, "Software
// Engineering Economics", 1981), which Open Hub's cost estimate uses
// with the organic constants. It estimates from size alone.
type basicCOCOMO struct {
	a, b, c, d float64
}

// basicCOCOMOModes gives the basic model's constants for each project
// type, as plugin_effort_basic_project_type names it.
var basicCOCOMOModes = map[string]basicCOCOMO{
	"organic":       {a: 2.4, b: 1.05, c: 2.5, d: 0.38},
	"semi-detached": {a: 3.0, b: 1.12, c: 2.5, d: 0.35},
	"embedded":      {a: 3.6, b: 1.20, c: 2.5, d: 0.32},
}

// estimate applies the model to sloc source lines.
//
//	PM   = a * KSLOC^b
//	TDEV = c * PM^d
func (model basicCOCOMO) estimate(sloc int64, price pricing) Estimate {
	if sloc <= 0 || model.a <= 0 {
		return Estimate{}
	}
	effort := model.a * math.Pow(float64(sloc)/1000, model.b)
	schedule := model.c * math.Pow(effort, model.d)
	return Estimate{
		EffortMonths:   effort,
		ScheduleMonths: schedule,
		Staff:          effort / schedule,
		Cost:           price.cost(effort),
	}
}
