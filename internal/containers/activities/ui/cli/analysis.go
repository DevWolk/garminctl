package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// The analyses borrow the watch themselves.

func (c *Commands) analyzeHistory(ctx context.Context, line *clix.Line) error {
	from := line.String("from", "", "first `DAY`, YYYY-MM-DD")
	to := line.String("to", "", "last `DAY`, YYYY-MM-DD")
	sport := line.String("sport", "", "`SPORT`, sub-sport or Garmin Connect activity type")
	n := line.Int("n", 0, "how many of the newest to show (default all)")
	connect := line.Bool("connect", false, "add activities from Garmin Connect")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	start, end, err := activities.DayRange(*from, *to)
	if err != nil {
		return err
	}

	h, err := c.Actions.ActivityHistory.Run(ctx, activities.HistoryQuery{Sport: *sport, From: start, To: end, Limit: *n, Connect: *connect})
	if err != nil {
		return err
	}

	return c.Print(h, func() {
		for _, e := range h.Activities {
			c.Out.Printf("%-28s %-8s %-16s %-14s %10s %8s  HR %3s/%3s\n", e.File, e.Source, startText(e.ActivitySummary), activities.SportName(e.ActivitySummary), km(e.DistanceM), duration(e.TimerSec), beats(e.AvgHR), beats(e.MaxHR))
		}

		c.Out.Printf("%d of %d activities: %d on the watch, %d kept on this computer, %d from Garmin Connect\n", len(h.Activities), h.Total, h.OnWatch, h.Journal, h.Connect)
		c.notes(h.Coverage)
	})
}

func (c *Commands) analyzeCompare(ctx context.Context, line *clix.Line) error {
	files, err := line.Read(2, clix.Any)
	if err != nil {
		return err
	}

	r, err := c.Actions.CompareActivities.Run(ctx, files)
	if err != nil {
		return err
	}

	return c.Print(r, func() {
		c.Out.Printf("%-10s", "")

		for _, act := range r.Activities {
			c.Out.Printf(" %16s", startText(act))
		}

		c.Out.Println()

		for _, m := range r.Metrics {
			c.Out.Printf("%-10s", m.Metric)

			for _, v := range m.Values {
				c.Out.Printf(" %16s", metricValue(m.Metric, v))
			}

			c.Out.Printf("  %s (%.1f %%)\n", m.Level, m.SpreadPct)
		}

		c.notes(r.Coverage)
	})
}

func (c *Commands) analyzeSimilar(ctx context.Context, line *clix.Line) error {
	n := line.Int("n", activities.DefaultSimilar, "how many to show")
	connect := line.Bool("connect", false, "also search Garmin Connect")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	r, err := c.Actions.SimilarActivities.Run(ctx, words[0], *n, *connect)
	if err != nil {
		return err
	}

	return c.Print(r, func() {
		if len(r.Similar) == 0 {
			c.Out.Println("no similar activities")
		}

		for _, s := range r.Similar {
			c.Out.Println(similarLine(s))
		}

		c.notes(r.Coverage)
	})
}

func (c *Commands) analyzeVolume(ctx context.Context, line *clix.Line) error {
	period := line.String("period", activities.PeriodWeek, "week, month or range")
	from := line.String("from", "", "first `DAY` of a range, YYYY-MM-DD")
	to := line.String("to", "", "last `DAY`, YYYY-MM-DD (default today)")
	count := line.Int("count", activities.DefaultVolumeCount, "how many weeks or months")
	connect := line.Bool("connect", false, "also count activities from Garmin Connect")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	start, end, err := activities.DayRange(*from, *to)
	if err != nil {
		return err
	}

	r, err := c.Actions.TrainingVolume.Run(ctx, *period, start, end, *count, *connect)
	if err != nil {
		return err
	}

	return c.Print(r, func() { c.printVolume(r) })
}

func (c *Commands) printVolume(r *activities.VolumeReport) {
	for _, p := range r.Periods {
		c.Out.Printf("%-22s %3d  %8s %8.2f km %5d m %6d kcal%s\n", p.Label, p.Total.Count, clix.Duration(p.Total.DurationSec), p.Total.DistanceM/1000, p.Total.AscentM, p.Total.Calories, changeText(p.Change.DurationPct))

		for _, sport := range slices.Sorted(maps.Keys(p.Sports)) {
			t := p.Sports[sport]
			c.Out.Printf("  %-20s %3d  %8s %8.2f km\n", sport, t.Count, clix.Duration(t.DurationSec), t.DistanceM/1000)
		}
	}

	c.notes(r.Coverage)
}

func (c *Commands) analyzeLoad(ctx context.Context, line *clix.Line) error {
	days := line.Int("days", activities.DefaultLoadDays, "days to show, ending today")
	rest := line.Float64("rest", 0, "resting heart rate, `BPM` (default the last 7 days from Garmin Connect)")
	maxHR := line.Float64("max", 0, "maximum heart rate, `BPM` (default the highest in an activity)")
	threshold := line.Float64("threshold", 0, "lactate threshold heart rate, `BPM` (default 90 % of the maximum)")
	connect := line.Bool("connect", false, "also use activities from Garmin Connect")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	m, err := c.Actions.TrainingLoad.Run(ctx, activities.LoadInputs{RestHR: *rest, MaxHR: *maxHR, ThresholdHR: *threshold}, *days, *connect)
	if err != nil {
		return err
	}

	return c.Print(m, func() {
		c.Out.Printf("resting HR %.0f (%s), maximum HR %.0f (%s), threshold HR %.0f\n", m.Inputs.RestHR, m.Inputs.RestSource, m.Inputs.MaxHR, m.Inputs.MaxSource, m.Inputs.ThresholdHR)
		c.Out.Printf("%-10s %6s %8s %8s %7s\n", "day", "hrTSS", "fitness", "fatigue", "form")

		for _, d := range m.Days {
			c.Out.Printf("%-10s %6.0f %8.1f %8.1f %7.1f\n", d.Date, d.TSS, d.CTL, d.ATL, d.TSB)
		}

		c.Out.Println(m.Scale)

		if m.WithoutHR > 0 {
			c.Out.Printf("%d activities have no heart rate and add no load\n", m.WithoutHR)
		}

		c.notes(m.Coverage)
	})
}

func (c *Commands) analyzeEffort(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	e, err := c.Actions.Effort.Run(ctx, words[0])
	if err != nil {
		return err
	}

	return c.Print(e, func() {
		c.Out.Printf("%s %s %s, %d records\n", e.Activity.File, e.Activity.Start.Local().Format("2006-01-02 15:04"), activities.SportName(e.Activity), e.Points)

		if e.Drift != nil {
			c.Out.Printf("cardiac drift %.1f %% (%s): %.2f then %.2f m/s per 100 bpm\n", e.Drift.Pct, e.Drift.Level, e.Drift.FirstHalf, e.Drift.SecondHalf)
		} else {
			c.Out.Println(e.DriftNote)
		}

		if len(e.Climbs) == 0 {
			c.Out.Println("no climbs")
		}

		for _, cl := range e.Climbs {
			c.Out.Printf("climb at %s: %.0f m gain over %.2f km, %.1f %%, %.0f m/h\n", clix.Duration(cl.StartSec), cl.GainM, cl.DistanceM/1000, cl.GradePct, cl.VAM)
		}
	})
}

func (c *Commands) analyzeStrength(ctx context.Context, line *clix.Line) error {
	exercise := line.String("exercise", "", "part of an exercise `NAME`, e.g. BENCH_PRESS")
	connect := line.Bool("connect", false, "also read sets from Garmin Connect")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	r, err := c.Actions.Strength.Run(ctx, *exercise, *connect)
	if err != nil {
		return err
	}

	return c.Print(r, func() { c.printStrength(r) })
}

func (c *Commands) printStrength(r *activities.StrengthReport) {
	if len(r.Exercises) == 0 {
		c.Out.Printf("no strength sets in %d workouts\n", r.Workouts)
	}

	if r.WithoutSets > 0 {
		c.Out.Printf("%d strength activities are known by their summary only; -connect reads their sets from Garmin Connect\n", r.WithoutSets)
	}

	if r.NotRead > 0 {
		c.Out.Printf("%d older strength workouts in Garmin Connect were not read\n", r.NotRead)
	}

	for _, ex := range r.Exercises {
		c.Out.Printf("%s: best e1RM %.1f kg%s\n", ex.Exercise, ex.BestE1RM, changeText(ex.TrendPct))

		for _, s := range ex.Sessions {
			c.Out.Printf("  %s %d sets, %d reps, top %.1f kg, working %.1f kg, e1RM %.1f\n", s.Date, s.Sets, s.Reps, s.TopKg, s.WorkingKg, s.BestE1RM)
		}

		if ex.Advice != "" {
			c.Out.Println("  next: " + ex.Advice)
		}
	}

	c.notes(r.Coverage)
}

func (c *Commands) notes(from activities.Coverage) {
	c.Out.Println("based on " + strings.Join(from.BasedOn, " and "))

	if from.Pending > 0 {
		c.Out.Printf("%d files of the watch are not decoded yet; run again with the watch connected for the rest\n", from.Pending)
	}

	for _, e := range from.Errors {
		c.ErrOut.Println("warning:", e)
	}
}

func similarLine(s activities.Similar) string {
	return fmt.Sprintf("%.2f  %-28s %-16s %10s %8s  HR %3s", s.Score, s.File, startText(s.ActivitySummary), km(s.DistanceM), duration(s.TimerSec), beats(s.AvgHR))
}

func startText(a activities.ActivitySummary) string {
	if a.Start.IsZero() {
		return "-"
	}

	return a.Start.Local().Format("2006-01-02 15:04")
}

func metricValue(metric string, v *float64) string {
	switch {
	case v == nil:
		return "-"
	case metric == "time" || metric == "pace":
		return clix.Duration(*v)
	case metric == "distance":
		return km(*v)
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", *v), ".0")
	}
}

func changeText(pct *float64) string {
	if pct == nil {
		return ""
	}

	return fmt.Sprintf("  %+.0f %%", *pct)
}
