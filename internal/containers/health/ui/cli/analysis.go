package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// analyzeUsage lists the analyze subcommands.
const analyzeUsage = "analyze history|compare|similar|volume|load|effort|strength"

// Analyze runs one analysis over the activity history.
func (c *Command) Analyze(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: " + analyzeUsage)
	}

	run := map[string]func(context.Context, []string) error{
		"history":  c.analyzeHistory,
		"compare":  c.analyzeCompare,
		"similar":  c.analyzeSimilar,
		"volume":   c.analyzeVolume,
		"load":     c.analyzeLoad,
		"effort":   c.analyzeEffort,
		"strength": c.analyzeStrength,
	}[args[0]]
	if run == nil {
		return fmt.Errorf("unknown analysis %q; usage: %s", args[0], analyzeUsage)
	}

	return run(ctx, args[1:])
}

func (c *Command) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("analyze "+name, flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)

	return fs
}

func (c *Command) analyzeHistory(ctx context.Context, args []string) error {
	fs := c.flags("history")
	from := fs.String("from", "", "first day, YYYY-MM-DD")
	to := fs.String("to", "", "last day, YYYY-MM-DD")
	sport := fs.String("sport", "", "sport, sub-sport or Garmin Connect activity type")
	n := fs.Int("n", 0, "how many of the newest to show (default all)")
	connect := fs.Bool("connect", false, "add activities from Garmin Connect")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	start, end, err := health.DayRange(*from, *to)
	if err != nil {
		return err
	}

	h, err := c.Actions.ActivityHistory.Run(ctx, health.HistoryQuery{Sport: *sport, From: start, To: end, Limit: *n, Connect: *connect})
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, h)
	}

	for _, e := range h.Activities {
		c.Out.Printf("%-28s %-8s %-16s %-14s %7.2f km %8s  HR %3d/%3d\n", e.File, e.Source, startText(e.ActivitySummary), health.SportName(e.ActivitySummary), e.Distance/1000, health.FormatDuration(e.Timer), e.AvgHR, e.MaxHR)
	}

	c.Out.Printf("%d activities: %d on the watch, %d kept after the watch deleted the file, %d from Garmin Connect\n", len(h.Activities), h.OnWatch, h.Journal, h.Connect)
	c.notes(h.Pending, h.Errors)

	return nil
}

func (c *Command) analyzeCompare(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: analyze compare FILE1 FILE2 [FILE...]")
	}

	cmp, err := c.Actions.CompareActivities.Run(ctx, args)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, cmp)
	}

	c.Out.Printf("%-10s", "")

	for _, act := range cmp.Activities {
		c.Out.Printf(" %16s", act.Start.Local().Format("2006-01-02 15:04"))
	}

	c.Out.Println()

	for _, m := range cmp.Metrics {
		c.Out.Printf("%-10s", m.Metric)

		for _, v := range m.Values {
			c.Out.Printf(" %16s", metricValue(m.Metric, v))
		}

		c.Out.Printf("  %s (%.1f %%)\n", m.Level, m.SpreadPct)
	}

	return nil
}

func (c *Command) analyzeSimilar(ctx context.Context, args []string) error {
	fs := c.flags("similar")
	n := fs.Int("n", health.DefaultSimilar, "how many to show")
	connect := fs.Bool("connect", false, "also search Garmin Connect")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	if fs.NArg() != 1 {
		return errors.New("usage: analyze similar [-n N] [-connect] FILE")
	}

	r, err := c.Actions.SimilarActivities.Run(ctx, fs.Arg(0), *n, *connect)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, r)
	}

	if len(r.Similar) == 0 {
		c.Out.Println("no similar activities")
	}

	for _, s := range r.Similar {
		c.Out.Printf("%.2f  %-28s %-16s %7.2f km %8s  HR %3d\n", s.Score, s.File, s.Start.Local().Format("2006-01-02 15:04"), s.Distance/1000, health.FormatDuration(s.Timer), s.AvgHR)
	}

	c.notes(r.Pending, r.Errors)

	return nil
}

func (c *Command) analyzeVolume(ctx context.Context, args []string) error {
	fs := c.flags("volume")
	period := fs.String("period", health.PeriodWeek, "week, month or range")
	from := fs.String("from", "", "first day of a range, YYYY-MM-DD")
	to := fs.String("to", "", "last day, YYYY-MM-DD (default today)")
	count := fs.Int("count", health.DefaultVolumeCount, "how many weeks or months")
	connect := fs.Bool("connect", false, "also count activities from Garmin Connect")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	start, end, err := health.DayRange(*from, *to)
	if err != nil {
		return err
	}

	r, err := c.Actions.TrainingVolume.Run(ctx, *period, start, end, *count, *connect)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, r)
	}

	for _, p := range r.Periods {
		c.Out.Printf("%-22s %3d  %8s %8.2f km %5d m %6d kcal%s\n", p.Label, p.Total.Count, health.FormatDuration(p.Total.DurationSec), p.Total.DistanceM/1000, p.Total.AscentM, p.Total.Calories, changeText(p.Change.DurationPct))

		sports := make([]string, 0, len(p.Sports))
		for s := range p.Sports {
			sports = append(sports, s)
		}

		slices.Sort(sports)

		for _, s := range sports {
			t := p.Sports[s]
			c.Out.Printf("  %-20s %3d  %8s %8.2f km\n", s, t.Count, health.FormatDuration(t.DurationSec), t.DistanceM/1000)
		}
	}

	c.notes(r.Pending, r.Errors)

	return nil
}

func (c *Command) analyzeLoad(ctx context.Context, args []string) error {
	fs := c.flags("load")
	days := fs.Int("days", health.DefaultLoadDays, "days to show, ending today")
	rest := fs.Float64("rest", 0, "resting heart rate (default the last 7 days from Garmin Connect)")
	maxHR := fs.Float64("max", 0, "maximum heart rate (default the highest in an activity)")
	threshold := fs.Float64("threshold", 0, "lactate threshold heart rate (default 90 % of the maximum)")
	connect := fs.Bool("connect", false, "also use activities from Garmin Connect")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	m, err := c.Actions.TrainingLoad.Run(ctx, health.LoadInputs{RestHR: *rest, MaxHR: *maxHR, ThresholdHR: *threshold}, *days, *connect)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, m)
	}

	c.Out.Printf("resting HR %.0f (%s), maximum HR %.0f (%s), threshold HR %.0f\n", m.Inputs.RestHR, m.Inputs.RestSource, m.Inputs.MaxHR, m.Inputs.MaxSource, m.Inputs.ThresholdHR)
	c.Out.Printf("%-10s %6s %8s %8s %7s\n", "day", "hrTSS", "fitness", "fatigue", "form")

	for _, d := range m.Days {
		c.Out.Printf("%-10s %6.0f %8.1f %8.1f %7.1f\n", d.Date, d.TSS, d.CTL, d.ATL, d.TSB)
	}

	c.Out.Println(m.Scale)

	if m.WithoutHR > 0 {
		c.Out.Printf("%d activities have no heart rate and add no load\n", m.WithoutHR)
	}

	c.notes(m.Pending, m.Errors)

	return nil
}

func (c *Command) analyzeEffort(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: analyze effort FILE")
	}

	e, err := c.Actions.Effort.Run(ctx, args[0])
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, e)
	}

	c.Out.Printf("%s %s %s, %d records\n", e.Activity.File, e.Activity.Start.Local().Format("2006-01-02 15:04"), health.SportName(e.Activity), e.Points)

	if e.Drift != nil {
		c.Out.Printf("cardiac drift %.1f %% (%s): %.2f then %.2f m/s per 100 bpm\n", e.Drift.Pct, e.Drift.Level, e.Drift.FirstHalf, e.Drift.SecondHalf)
	} else {
		c.Out.Println(e.DriftNote)
	}

	if len(e.Climbs) == 0 {
		c.Out.Println("no climbs")
	}

	for _, cl := range e.Climbs {
		c.Out.Printf("climb at %s: %.0f m gain over %.2f km, %.1f %%, %.0f m/h\n", health.FormatDuration(cl.StartSec), cl.GainM, cl.DistanceM/1000, cl.GradePct, cl.VAM)
	}

	return nil
}

func (c *Command) analyzeStrength(ctx context.Context, args []string) error {
	fs := c.flags("strength")
	exercise := fs.String("exercise", "", "part of an exercise name, e.g. BENCH_PRESS")
	connect := fs.Bool("connect", false, "also read sets from Garmin Connect")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	r, err := c.Actions.Strength.Run(ctx, *exercise, *connect)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, r)
	}

	if len(r.Exercises) == 0 {
		c.Out.Printf("no strength sets in %d workouts\n", r.Workouts)
	}

	if r.WithoutSets > 0 {
		c.Out.Printf("%d strength activities are no longer on the watch; -connect reads their sets from Garmin Connect\n", r.WithoutSets)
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

	c.notes(r.Pending, r.Errors)

	return nil
}

func (c *Command) notes(pending int, errs []string) {
	if pending > 0 {
		c.Out.Printf("%d watch files still being decoded; run again for the rest\n", pending)
	}

	for _, e := range errs {
		c.ErrOut.Println("warning:", e)
	}
}

func startText(a health.ActivitySummary) string {
	if a.Start.IsZero() {
		return "-"
	}

	return a.Start.Local().Format("2006-01-02 15:04")
}

func metricValue(metric string, v float64) string {
	switch {
	case v == 0:
		return "-"
	case metric == "time" || metric == "pace":
		return health.FormatDuration(v)
	case metric == "distance":
		return fmt.Sprintf("%.2f km", v/1000)
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")
	}
}

func changeText(pct *float64) string {
	if pct == nil {
		return ""
	}

	return fmt.Sprintf("  %+.0f %%", *pct)
}
