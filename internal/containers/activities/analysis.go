package activities

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// ---------- comparing activities ----------

// Spread levels of a compared metric.
const (
	spreadSimilar  = 10.0 // percent
	spreadModerate = 25.0
)

// MetricSpread is one metric across compared activities.
type MetricSpread struct {
	Metric    string     `json:"metric"`
	Unit      string     `json:"unit"`
	Values    []*float64 `json:"values"` // in the order of the activities; null for one without the metric, or with 0
	SpreadPct float64    `json:"spreadPct"`
	Level     string     `json:"level"` // similar (<10 %), moderate (<25 %) or large
}

// Comparison sets 2 to 5 activities side by side.
type Comparison struct {
	Coverage

	Activities []ActivitySummary `json:"activities"`
	Metrics    []MetricSpread    `json:"metrics"`
}

// compare compares time, pace, distance and heart rate of 2 to 5 activities.
func compare(acts []ActivitySummary) *Comparison {
	metrics := []struct {
		name, unit string
		value      func(ActivitySummary) float64
	}{
		{"time", "s", func(a ActivitySummary) float64 { return a.TimerSec }},
		{"distance", "m", func(a ActivitySummary) float64 { return a.DistanceM }},
		{"pace", "s/km", pace},
		{"avgHr", "bpm", func(a ActivitySummary) float64 { return float64(a.AvgHR) }},
		{"maxHr", "bpm", func(a ActivitySummary) float64 { return float64(a.MaxHR) }},
		{"ascent", "m", func(a ActivitySummary) float64 { return float64(a.AscentM) }},
	}

	out := &Comparison{Activities: acts}

	for _, m := range metrics {
		var present []float64

		values := make([]*float64, len(acts))
		for i, a := range acts {
			if v := round2(m.value(a)); v > 0 {
				values[i], present = &v, append(present, v)
			}
		}

		if len(present) < 2 {
			continue
		}

		spread := spreadPct(present)

		out.Metrics = append(out.Metrics, MetricSpread{Metric: m.name, Unit: m.unit, Values: values, SpreadPct: round2(spread), Level: spreadLevel(spread)})
	}

	return out
}

func pace(a ActivitySummary) float64 {
	if a.DistanceM < 1 || a.TimerSec <= 0 {
		return 0
	}

	return a.TimerSec / (a.DistanceM / 1000)
}

// spreadPct is (max - min) / mean of the values, in percent.
func spreadPct(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}

	return (slices.Max(values) - slices.Min(values)) / (sum / float64(len(values))) * 100
}

func spreadLevel(pct float64) string {
	switch {
	case pct < spreadSimilar:
		return "similar"
	case pct < spreadModerate:
		return "moderate"
	default:
		return "large"
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Similar is an activity like the target, with a score from 0 to 1.
type Similar struct {
	ActivitySummary

	Score float64 `json:"score"`
}

// Tolerances of findSimilar.
const (
	similarSpan   = 0.20 // distance and duration
	similarAscent = 0.30
	similarMin    = 0.3 // lowest score kept
)

// findSimilar returns activities of the same sport whose distance and
// duration are within 20 % of the target and ascent within 30 %, best first.
func findSimilar(target ActivitySummary, pool []ActivitySummary, limit int) []Similar {
	out := []Similar{}

	for _, a := range pool {
		if a.File == target.File || a.Sport != target.Sport || (a.SubSport != target.SubSport && a.SubSport != "" && target.SubSport != "") {
			continue
		}

		if s, ok := similarity(target, a); ok && s > similarMin {
			out = append(out, Similar{ActivitySummary: a, Score: round2(s)})
		}
	}

	slices.SortStableFunc(out, func(x, y Similar) int { return cmp.Compare(y.Score, x.Score) })

	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}

	return out
}

// similarity scores 1 minus the mean share of each tolerance used; false when
// any metric is outside its tolerance.
func similarity(t, a ActivitySummary) (float64, bool) {
	checks := []struct {
		want, got, tol float64
	}{
		{t.TimerSec, a.TimerSec, similarSpan},
		{t.DistanceM, a.DistanceM, similarSpan},
		{float64(t.AscentM), float64(a.AscentM), similarAscent},
	}

	used, n := 0.0, 0

	for _, c := range checks {
		if c.want <= 0 && c.got <= 0 {
			continue
		}

		if c.want <= 0 || c.got <= 0 {
			if c.tol == similarAscent && math.Abs(c.want-c.got) < 10 { // a few metres of ascent on a flat route
				continue
			}

			return 0, false
		}

		share := math.Abs(c.got-c.want) / c.want / c.tol
		if share > 1 {
			return 0, false
		}

		used += share
		n++
	}

	if n == 0 {
		return 0, false
	}

	return 1 - used/float64(n), true
}

// ---------- training volume ----------

// VolumeTotals sums activities.
type VolumeTotals struct {
	Count       int     `json:"count"`
	DurationSec float64 `json:"durationSec"`
	DistanceM   float64 `json:"distanceM"`
	AscentM     int     `json:"ascentM"`
	Calories    int     `json:"calories"`
}

func (v *VolumeTotals) add(a ActivitySummary) {
	v.Count++
	v.DurationSec += a.TimerSec
	v.DistanceM += a.DistanceM
	v.AscentM += a.AscentM
	v.Calories += a.Calories
}

// VolumeChange compares a period with the one before it, in percent; nil
// when the earlier period had none.
type VolumeChange struct {
	DurationPct *float64 `json:"durationPct,omitempty"`
	DistancePct *float64 `json:"distancePct,omitempty"`
	CountPct    *float64 `json:"countPct,omitempty"`
}

// VolumePeriod is the training of one week, month or date range.
type VolumePeriod struct {
	Label  string                  `json:"label"` // 2026-W48, 2026-11 or from..to
	From   string                  `json:"from"`
	To     string                  `json:"to"` // last day
	Total  VolumeTotals            `json:"total"`
	Sports map[string]VolumeTotals `json:"sports"` // by sub-sport when it has one
	Change VolumeChange            `json:"changeFromPrevious"`
}

// Volume periods.
const (
	PeriodWeek  = "week"
	PeriodMonth = "month"
	PeriodRange = "range"
)

// volume sums activities per ISO week (Monday to Sunday), calendar month or
// a date range, newest first. count is how many weeks or months end with the
// one holding to; a range compares from..to with the same number of days
// before it.
func volume(acts []ActivitySummary, period string, from, to time.Time, count int) ([]VolumePeriod, error) {
	bounds, err := volumeBounds(period, from, to, count)
	if err != nil {
		return nil, err
	}

	periods := make([]VolumePeriod, len(bounds))

	for i, b := range bounds {
		p := VolumePeriod{From: b[0].Format(time.DateOnly), To: b[1].AddDate(0, 0, -1).Format(time.DateOnly), Sports: map[string]VolumeTotals{}}
		p.Label = periodLabel(period, b[0], p)

		for _, a := range acts {
			t := a.Start.In(to.Location())
			if t.Before(b[0]) || !t.Before(b[1]) {
				continue
			}

			p.Total.add(a)

			name := SportName(a)
			s := p.Sports[name]
			s.add(a)
			p.Sports[name] = s
		}

		periods[i] = p
	}

	for i := range len(periods) - 1 {
		periods[i].Change = change(periods[i].Total, periods[i+1].Total)
	}

	return periods[:len(periods)-1], nil
}

// volumeBounds returns the start and end of each period volume sums, newest
// first, and one more to compare the last with.
func volumeBounds(period string, from, to time.Time, count int) ([][2]time.Time, error) {
	to = day(to)
	count = max(count, 1)

	var bounds [][2]time.Time

	switch period {
	case PeriodWeek, "":
		start := to.AddDate(0, 0, -((int(to.Weekday()) + 6) % 7))
		for i := range count + 1 {
			s := start.AddDate(0, 0, -7*i)
			bounds = append(bounds, [2]time.Time{s, s.AddDate(0, 0, 7)})
		}
	case PeriodMonth:
		start := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, to.Location())
		for i := range count + 1 {
			s := start.AddDate(0, -i, 0)
			bounds = append(bounds, [2]time.Time{s, s.AddDate(0, 1, 0)})
		}
	case PeriodRange:
		if from.IsZero() || day(from).After(to) {
			return nil, refusal.Invalidf("a range needs from on or before to")
		}

		s, e := day(from), to.AddDate(0, 0, 1)
		n := int(e.Sub(s).Hours()/24 + 0.5)
		bounds = [][2]time.Time{{s, e}, {s.AddDate(0, 0, -n), s}}
	default:
		return nil, refusal.Invalidf("period is week, month or range")
	}

	return bounds, nil
}

func periodLabel(period string, start time.Time, p VolumePeriod) string {
	switch period {
	case PeriodMonth:
		return start.Format("2006-01")
	case PeriodRange:
		return p.From + ".." + p.To
	default:
		y, w := start.ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	}
}

func change(now, before VolumeTotals) VolumeChange {
	pct := func(a, b float64) *float64 {
		if b <= 0 {
			return nil
		}

		v := round2((a - b) / b * 100)

		return &v
	}

	return VolumeChange{DurationPct: pct(now.DurationSec, before.DurationSec), DistancePct: pct(now.DistanceM, before.DistanceM), CountPct: pct(float64(now.Count), float64(before.Count))}
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// ---------- load model ----------

// Load model time constants in days.
const (
	ctlDays          = 42
	atlDays          = 7
	thresholdOfMaxHR = 0.9
	maxIntensity     = 1.5
)

// LoadInputs are the heart rates the load model needs.
type LoadInputs struct {
	RestHR      float64 `json:"restHr"`
	MaxHR       float64 `json:"maxHr"`
	ThresholdHR float64 `json:"thresholdHr"`
	RestSource  string  `json:"restSource"`
	MaxSource   string  `json:"maxSource"`
}

// LoadDay is one day of the load model.
type LoadDay struct {
	Date string  `json:"date"`
	TSS  float64 `json:"tss"`
	CTL  float64 `json:"fitness"` // chronic training load, 42-day average
	ATL  float64 `json:"fatigue"` // acute training load, 7-day average
	TSB  float64 `json:"form"`    // CTL - ATL
}

// LoadModel is the model's days, newest last.
type LoadModel struct {
	Coverage

	Scale  string     `json:"scale"`
	Inputs LoadInputs `json:"inputs"`
	Days   []LoadDay  `json:"days"`
	// Activities without an average heart rate add no load.
	WithoutHR int `json:"activitiesWithoutHr"`
}

// hrTSS is the heart-rate training stress of one activity: hours x IF^2 x
// 100, with IF = (avgHR - rest) / (threshold - rest), at most 1.5.
func hrTSS(a ActivitySummary, in LoadInputs) float64 {
	if a.AvgHR <= 0 || a.TimerSec <= 0 || in.ThresholdHR <= in.RestHR {
		return 0
	}

	intensity := (float64(a.AvgHR) - in.RestHR) / (in.ThresholdHR - in.RestHR)
	intensity = min(max(intensity, 0), maxIntensity)

	return a.TimerSec / 3600 * intensity * intensity * 100
}

// trainingLoad runs the model from the first activity through the day of to and
// returns the last days. ThresholdHR falls back to 90 % of MaxHR.
func trainingLoad(acts []ActivitySummary, in LoadInputs, to time.Time, days int) (*LoadModel, error) {
	if in.ThresholdHR <= 0 {
		in.ThresholdHR = math.Round(in.MaxHR * thresholdOfMaxHR)
	}

	if in.RestHR <= 0 || in.ThresholdHR <= in.RestHR {
		return nil, refusal.Invalidf("resting heart rate %.0f must be below the threshold %.0f", in.RestHR, in.ThresholdHR)
	}

	days = max(days, 1)
	to = day(to)
	out := &LoadModel{Scale: "hrTSS estimated by garminctl from duration and average heart rate; Garmin's own acute and chronic load use a different scale", Inputs: in, Days: []LoadDay{}}

	daily := map[string]float64{}
	first := to.AddDate(0, 0, 1-days)

	for _, a := range acts {
		t := day(a.Start.In(to.Location()))
		if t.After(to) {
			continue
		}

		if a.AvgHR <= 0 {
			out.WithoutHR++
			continue
		}

		daily[t.Format(time.DateOnly)] += hrTSS(a, in)

		if t.Before(first) {
			first = t
		}
	}

	ctl, atl := 0.0, 0.0
	keep := to.AddDate(0, 0, 1-days)

	for d := first; !d.After(to); d = d.AddDate(0, 0, 1) {
		tss := daily[d.Format(time.DateOnly)]
		ctl += (tss - ctl) / ctlDays
		atl += (tss - atl) / atlDays

		if !d.Before(keep) {
			out.Days = append(out.Days, LoadDay{Date: d.Format(time.DateOnly), TSS: round2(tss), CTL: round2(ctl), ATL: round2(atl), TSB: round2(ctl - atl)})
		}
	}

	return out, nil
}

// ---------- cardiac drift and climbs ----------

// Drift thresholds in percent and the shortest effort.
const (
	driftLow       = 5.0
	driftHigh      = 10.0
	driftMinEffort = 3600.0
)

// Drift compares speed per heartbeat in the two halves of an effort.
type Drift struct {
	FirstHalf  float64 `json:"firstHalf"`  // m/s per 100 bpm
	SecondHalf float64 `json:"secondHalf"` // m/s per 100 bpm
	Pct        float64 `json:"pct"`        // drop of the second half
	Level      string  `json:"level"`      // low (<5 %), moderate (<10 %) or high
}

// cardiacDrift measures how much less speed each heartbeat buys in the
// second half of an effort of at least 60 minutes.
func cardiacDrift(points []TrackPoint) (*Drift, error) {
	var moving []TrackPoint

	for _, p := range points {
		if p.HR > 0 && p.Speed != nil && *p.Speed > 0 {
			moving = append(moving, p)
		}
	}

	if len(moving) < 2 || moving[len(moving)-1].Sec-moving[0].Sec < driftMinEffort {
		return nil, errors.New("cardiac drift needs at least 60 minutes with heart rate and speed")
	}

	mid := moving[0].Sec + (moving[len(moving)-1].Sec-moving[0].Sec)/2
	ratio := func(first bool) float64 {
		spd, hr := 0.0, 0.0

		for _, p := range moving {
			if (p.Sec < mid) == first {
				spd += *p.Speed
				hr += float64(p.HR)
			}
		}

		return spd / hr * 100
	}

	a, b := ratio(true), ratio(false)
	pct := (a - b) / a * 100

	level := "high"

	switch {
	case pct < driftLow:
		level = "low"
	case pct < driftHigh:
		level = "moderate"
	}

	return &Drift{FirstHalf: round2(a), SecondHalf: round2(b), Pct: round2(pct), Level: level}, nil
}

// Climb detection.
const (
	climbGrade   = 0.03
	climbWindowM = 100.0
	climbEndSec  = 30.0
	climbMinGain = 50.0
	climbMinSec  = 120.0
)

// Climb is one sustained climb.
type Climb struct {
	StartSec  float64 `json:"startSec"`
	EndSec    float64 `json:"endSec"`
	DistanceM float64 `json:"distanceM"`
	GainM     float64 `json:"gainM"`
	GradePct  float64 `json:"gradePct"`
	VAM       float64 `json:"vam"` // metres climbed per hour
}

// climbPoint is a point of the track with a distance and an altitude.
type climbPoint struct{ t, dist, alt float64 }

// climbs finds stretches where the grade over 100 m stays at 3 % or more,
// ending after 30 s below it, with at least 50 m gain and 120 s.
func climbs(points []TrackPoint) []Climb {
	var pts []climbPoint

	for _, p := range points {
		if p.Distance == nil || p.Altitude == nil {
			continue
		}

		if *p.Distance > 0 || len(pts) > 0 {
			pts = append(pts, climbPoint{p.Sec, *p.Distance, *p.Altitude})
		}
	}

	grade := grades(pts)
	out := []Climb{}
	start, lastUp := -1, -1

	for i := range pts {
		up := grade[i] >= climbGrade

		switch {
		case up && start < 0:
			start, lastUp = i, i
		case up:
			lastUp = i
		case start >= 0 && pts[i].t-pts[lastUp].t >= climbEndSec:
			out = appendClimb(out, pts, start, lastUp)
			start = -1
		}
	}

	if start >= 0 {
		out = appendClimb(out, pts, start, lastUp)
	}

	return out
}

// grades is the grade from each point to the first point 100 m further on.
func grades(pts []climbPoint) []float64 {
	g := make([]float64, len(pts))
	j := 0

	for i := range pts {
		j = max(j, i)
		for j < len(pts) && pts[j].dist-pts[i].dist < climbWindowM {
			j++
		}

		if j < len(pts) {
			g[i] = (pts[j].alt - pts[i].alt) / (pts[j].dist - pts[i].dist)
		}
	}

	return g
}

func appendClimb(out []Climb, pts []climbPoint, from, to int) []Climb {
	end := to
	for end+1 < len(pts) && pts[end+1].dist-pts[to].dist < climbWindowM {
		end++
	}

	a, b := pts[from], pts[end]
	gain, dist, sec := b.alt-a.alt, b.dist-a.dist, b.t-a.t

	if gain < climbMinGain || sec < climbMinSec || dist <= 0 {
		return out
	}

	return append(out, Climb{StartSec: a.t, EndSec: b.t, DistanceM: round2(dist), GainM: round2(gain), GradePct: round2(gain / dist * 100), VAM: math.Round(gain / sec * 3600)})
}

// ---------- strength ----------

// StrengthSet is one set of a strength activity.
type StrengthSet struct {
	Exercise    string  `json:"exercise"` // CATEGORY/NAME, e.g. BENCH_PRESS/BARBELL_BENCH_PRESS
	Reps        int     `json:"reps"`
	WeightKg    float64 `json:"weightKg,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

// e1RM is the Epley estimate of the one-repetition maximum: kg x (1 + reps/30).
func e1RM(kg float64, reps int) float64 {
	if kg <= 0 || reps <= 0 {
		return 0
	}

	if reps == 1 {
		return kg
	}

	return kg * (1 + float64(reps)/30)
}

// StrengthSession is the sets of one exercise in one activity.
type StrengthSession struct {
	Date      string  `json:"date"`
	Source    string  `json:"source"` // file name or Connect activity id
	Sets      int     `json:"sets"`
	Reps      int     `json:"reps"`
	TopKg     float64 `json:"topKg"`
	WorkingKg float64 `json:"workingKg"` // heaviest weight lifted for 5 or more reps
	BestE1RM  float64 `json:"bestE1rm"`
}

// ExerciseProgress is the history of one exercise, oldest first.
type ExerciseProgress struct {
	Exercise string            `json:"exercise"`
	Sessions []StrengthSession `json:"sessions"`
	BestE1RM float64           `json:"bestE1rm"`
	TrendPct *float64          `json:"trendPct,omitempty"` // last session's e1RM against the first
	NextKg   float64           `json:"nextKg,omitempty"`
	Advice   string            `json:"advice,omitempty"`
}

// StrengthWorkout is one activity's sets.
type StrengthWorkout struct {
	Date   string
	Source string
	Sets   []StrengthSet
}

// Load steps of the next-weight suggestion.
const (
	smallStepKg = 1.25
	largeStepKg = 2.5
	repsToAdd   = 8 // a working set of 8 or more reps earns more weight
	minWorkReps = 5
)

// strengthProgress groups sets by exercise, oldest session first, and
// suggests the next working weight.
func strengthProgress(workouts []StrengthWorkout, exercise string) []ExerciseProgress {
	byExercise := map[string][]StrengthSession{}

	for _, w := range workouts {
		sessions := map[string]*StrengthSession{}

		for _, s := range w.Sets {
			if s.Exercise == "" || s.Reps <= 0 || (exercise != "" && !strings.Contains(strings.ToUpper(s.Exercise), strings.ToUpper(exercise))) {
				continue
			}

			ss, ok := sessions[s.Exercise]
			if !ok {
				ss = &StrengthSession{Date: w.Date, Source: w.Source}
				sessions[s.Exercise] = ss
			}

			ss.Sets++
			ss.Reps += s.Reps
			ss.TopKg = max(ss.TopKg, s.WeightKg)
			ss.BestE1RM = max(ss.BestE1RM, round2(e1RM(s.WeightKg, s.Reps)))

			if s.Reps >= minWorkReps {
				ss.WorkingKg = max(ss.WorkingKg, s.WeightKg)
			}
		}

		for name, ss := range sessions {
			byExercise[name] = append(byExercise[name], *ss)
		}
	}

	out := make([]ExerciseProgress, 0, len(byExercise))

	for name, sessions := range byExercise {
		slices.SortStableFunc(sessions, func(a, b StrengthSession) int { return cmp.Compare(a.Date, b.Date) })
		p := ExerciseProgress{Exercise: name, Sessions: sessions}

		for _, s := range sessions {
			p.BestE1RM = max(p.BestE1RM, s.BestE1RM)
		}

		first, last := sessions[0], sessions[len(sessions)-1]
		if len(sessions) > 1 && first.BestE1RM > 0 {
			v := round2((last.BestE1RM - first.BestE1RM) / first.BestE1RM * 100)
			p.TrendPct = &v
		}

		p.NextKg, p.Advice = nextWeight(workouts, name, last)
		out = append(out, p)
	}

	slices.SortFunc(out, func(a, b ExerciseProgress) int { return cmp.Compare(a.Exercise, b.Exercise) })

	return out
}

// nextWeight suggests the next working weight from the last session: more
// weight when every working set reached 8 reps, the same weight otherwise.
func nextWeight(workouts []StrengthWorkout, exercise string, last StrengthSession) (float64, string) {
	if last.WorkingKg <= 0 {
		return 0, "no working set of 5 or more reps with weight; log weights to get a suggestion"
	}

	allReached := true

	for _, w := range workouts {
		if w.Source != last.Source {
			continue
		}

		for _, s := range w.Sets {
			if s.Exercise == exercise && s.WeightKg == last.WorkingKg && s.Reps < repsToAdd {
				allReached = false
			}
		}
	}

	if !allReached {
		return last.WorkingKg, fmt.Sprintf("stay at %.2f kg until every working set reaches %d reps", last.WorkingKg, repsToAdd)
	}

	step := smallStepKg
	if last.WorkingKg >= 40 {
		step = largeStepKg
	}

	return last.WorkingKg + step, fmt.Sprintf("every working set reached %d reps: add %.2f kg", repsToAdd, step)
}
