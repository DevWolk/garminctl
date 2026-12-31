// Package cli offers activities, health and training analysis on the command line.
package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions health.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "activities", Args: "[-n N] [-wait]", Help: "list activities; -wait finishes decoding all files", Run: (*Commands).activities},
		{Name: "activity", Args: "[-export gpx|tcx|csv] [-o OUT] FILE", Help: "one activity with laps and a downsampled track; -export writes the whole track", Run: (*Commands).activity},
		{Name: "analyze history", Args: "[-from DAY] [-to DAY] [-sport SPORT] [-n N] [-connect]", Help: "activities on the watch, kept after deletion, and from Connect", Run: (*Commands).analyzeHistory},
		{Name: "analyze compare", Args: "FILE1 FILE2...", Help: "compare 2 to 5 activities (connect:ID for Connect ones)", Run: (*Commands).analyzeCompare},
		{Name: "analyze similar", Args: "[-n N] [-connect] FILE", Help: "activities of the same sport, distance and duration", Run: (*Commands).analyzeSimilar},
		{Name: "analyze volume", Args: "[-period week|month|range] [-from DAY] [-to DAY] [-count N] [-connect]", Help: "training volume per period with the change from the one before", Run: (*Commands).analyzeVolume},
		{Name: "analyze load", Args: "[-days N] [-rest BPM] [-max BPM] [-threshold BPM] [-connect]", Help: "fitness, fatigue and form from heart-rate training stress", Run: (*Commands).analyzeLoad},
		{Name: "analyze effort", Args: "FILE", Help: "cardiac drift and climbs of a watch activity", Run: (*Commands).analyzeEffort},
		{Name: "analyze strength", Args: "[-exercise NAME] [-connect]", Help: "sets, estimated one-rep max and next weight per exercise", Run: (*Commands).analyzeStrength},
		{Name: "health", Args: "[-days N]", Help: "daily health from Garmin Connect", Run: (*Commands).daily},
		{Name: "health day", Args: "DAY", Help: "intraday heart rate, stress, body battery, SpO2, respiration, steps, sleep and water", Run: (*Commands).day},
		{Name: "health history", Args: "[DAYS]", Help: "health history for up to a year", Run: (*Commands).history},
		{Name: "health extras", Help: "fitness metrics, records, badges and weight history", Run: (*Commands).extras},
		{Name: "health weight", Args: "KG", Help: "log a weigh-in in Garmin Connect", Run: (*Commands).weight},
		{Name: "health weigh-ins", Args: "DAY", Help: "a day's weight entries with their ids", Run: (*Commands).weighIns},
		{Name: "health rm-weight", Args: "DAY ID", Help: "delete a weight entry from Garmin Connect", Run: (*Commands).removeWeight},
		{Name: "health water", Args: "ML [DAY]", Help: "add water to a day's intake (negative takes it away)", Run: (*Commands).water},
		{Name: "health activities", Args: "[-n N] [-start N] [-from DAY] [-to DAY] [-type KEY] [-search WORDS]", Help: "activities stored in Garmin Connect", Run: (*Commands).connectActivities},
		{Name: "health activity", Args: "ID", Help: "one Connect activity with effort, laps, zones, weather and sets", Run: (*Commands).connectActivity},
		{Name: "health edit", Args: "[-name TEXT] [-description TEXT] [-type KEY] [-rpe EFFORT] [-feel FEEL] ID", Help: "change the given fields of a Connect activity", Run: (*Commands).edit},
		{Name: "health sets", Args: "ID SETS.json", Help: "replace the strength sets of a Connect activity with a JSON list of {category, exercise, reps, weightKg, type, durationSec}", Run: (*Commands).sets},
		{Name: "health rm-activity", Args: "ID", Help: "delete an activity from Garmin Connect", Run: (*Commands).removeActivity},
		{Name: "health import", Args: "FILE", Help: "import a FIT, GPX or TCX file into Garmin Connect", Run: (*Commands).importFile},
		{Name: "health goals", Args: "[STATUS]", Help: "Connect goals: active, future or past", Run: (*Commands).goals},
		{Name: "health challenges", Help: "badge, ad hoc and virtual challenges", Run: (*Commands).challenges},
		{Name: "health gear", Help: "gear with distance and activity totals", Run: (*Commands).gear},
		{Name: "health gear-link", Args: "[-unlink] GEAR ACTIVITY", Help: "add gear to an activity, or remove it", Run: (*Commands).linkGear},
	}
}

const (
	defaultActivities = 30
	defaultHistory    = 90
	maxBadgesShown    = 10
)

func (c *Commands) activities(ctx context.Context, line *clix.Line) error {
	n := line.Int("n", defaultActivities, "how many to show")
	wait := line.Bool("wait", false, "decode every file before answering")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	list, err := c.Actions.ListActivities.Run(ctx, *wait)
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for i, a := range list.Activities {
			if i >= *n {
				break
			}

			c.Out.Printf("%-28s %-16s %-10s %7.2f km %8s %4d kcal  HR %3d/%3d\n", a.File, a.Start.Local().Format("2006-01-02 15:04"), a.Sport, a.Distance/1000, health.FormatDuration(a.Timer), a.Calories, a.AvgHR, a.MaxHR)
		}

		if list.Pending > 0 {
			c.Out.Printf("%d of %d files still being decoded in the background; run again (or use -wait)\n", list.Pending, list.Total)
		}
	})
}

func (c *Commands) activity(ctx context.Context, line *clix.Line) error {
	format := line.String("export", "", "write the activity as gpx, tcx or csv")
	out := line.String("o", "", "with -export: write to `OUT` instead of standard output")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	if *format != "" {
		return c.export(ctx, words[0], *format, *out)
	}

	if *out != "" {
		return clix.UsageErrorf("-o needs -export")
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ActivityDetail, error) {
		return c.Actions.ReadActivity.Run(ctx, sess, words[0], 0) // default track resolution
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() {
		c.Out.Printf("%s %s %s: %.2f km in %s, %d kcal, HR %d avg / %d max, %d m up, %d points, %d laps\n",
			d.File, d.Start.Local().Format("2006-01-02 15:04"), d.Sport, d.Distance/1000, health.FormatDuration(d.Timer), d.Calories, d.AvgHR, d.MaxHR, d.Ascent, len(d.Points), len(d.Laps))

		for i, l := range d.Laps {
			c.Out.Printf("  lap %2d  %8s  %6.2f km  HR %3d\n", i+1, health.FormatDuration(l.Elapsed), l.Distance/1000, l.AvgHR)
		}
	})
}

// export writes the whole track to a file or to standard output.
func (c *Commands) export(ctx context.Context, name, format, out string) error {
	exp, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ExportedActivity, error) {
		return c.Actions.ExportActivity.Run(ctx, sess, name, format)
	})
	if err != nil {
		return err
	}

	if out == "" {
		_, err = c.Out.Write(exp.Data)
		return err
	}

	if err := os.WriteFile(out, exp.Data, 0o600); err != nil {
		return err
	}

	c.ErrOut.Printf("wrote %s: %d points, %d bytes\n", out, exp.Points, len(exp.Data))

	return nil
}

func (c *Commands) extras(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	x, err := c.Manager.Use(ctx, c.Actions.Extras.Run)
	if err != nil {
		return err
	}

	return c.Print(x, func() { c.printExtras(x) })
}

func (c *Commands) printExtras(x *health.Extras) {
	if x.VO2Max > 0 {
		c.Out.Printf("VO2 max %.1f (%s)\n", x.VO2Max, x.VO2MaxDate)
	}

	if x.FitnessAge > 0 {
		c.Out.Printf("fitness age %.0f (chronological %d)\n", x.FitnessAge, x.ChronologicalA)
	}

	if x.HRV != nil {
		c.Out.Printf("HRV last night %d ms, weekly %d ms, %s\n", x.HRV.LastNight, x.HRV.WeeklyAvg, x.HRV.Status)
	}

	for _, r := range x.Records {
		c.Out.Printf("record  %-24s %-12s %s\n", r.Label, r.Display, r.Date)
	}

	for i, b := range x.Badges {
		if i >= maxBadgesShown {
			c.Out.Printf("… %d more badges\n", len(x.Badges)-maxBadgesShown)
			break
		}

		c.Out.Printf("badge   %-32s %s (%d pt)\n", b.Name, b.Date, b.Points)
	}

	for _, w := range x.Weight {
		c.Out.Printf("weight  %s %.1f kg\n", w.Date, w.Kg)
	}

	for _, e := range x.Errors {
		c.Out.Println("error:", e)
	}
}

func (c *Commands) weight(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	kg, err := strconv.ParseFloat(words[0], 64)
	if err != nil {
		return clix.UsageErrorf("%q is not a number of kilograms", words[0])
	}

	_, err = c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, c.Actions.LogWeight.Run(ctx, sess, kg, time.Time{})
	})
	if err != nil {
		return err
	}

	c.Out.Printf("logged %.1f kg in Garmin Connect\n", kg)

	return nil
}

func (c *Commands) history(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 1)
	if err != nil {
		return err
	}

	days := defaultHistory

	if len(words) > 0 {
		days, err = strconv.Atoi(words[0])
		if err != nil || days <= 0 {
			return clix.UsageErrorf("%q is not a number of days", words[0])
		}
	}

	rows, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]health.DailyHealth, error) {
		return c.Actions.History.Run(ctx, sess, days)
	})
	if err != nil {
		return err
	}

	return c.Print(rows, func() {
		for _, r := range rows {
			c.Out.Printf("%s\n", historyLine(r))
		}
	})
}

// historyLine formats one history row; a field the source did not provide
// prints as "-" and a day without data prints its error.
func historyLine(r health.DailyHealth) string {
	if r.Error != "" {
		return r.Date + " " + r.Error
	}

	battery := fmt.Sprintf("%3d-%3d", r.BodyBatteryLow, r.BodyBatteryHigh)

	return fmt.Sprintf("%s steps %6s  rhr %3s  stress %3s  bb %s  sleep %s", r.Date, healthInt(r, "steps", r.Steps), healthInt(r, "restingHr", r.RestingHR), healthInt(r, "avgStress", r.AvgStress), healthCell(r, "bodyBatteryHigh", battery), healthCell(r, "sleepSec", health.FormatDuration(float64(r.SleepSec))))
}

// dailyLine formats one row of the daily table with the same rules.
func dailyLine(d health.DailyHealth) string {
	if d.Error != "" {
		return fmt.Sprintf("%-10s %s", d.Date, d.Error)
	}

	battery := fmt.Sprintf("%3d-%-3d", d.BodyBatteryLow, d.BodyBatteryHigh)

	return fmt.Sprintf("%-10s %6s %5s %4s %6s %7s %7s %5s", d.Date, healthInt(d, "steps", d.Steps), healthInt(d, "stepGoal", d.StepGoal), healthInt(d, "restingHr", d.RestingHR), healthInt(d, "avgStress", d.AvgStress), healthCell(d, "bodyBatteryHigh", battery), healthCell(d, "sleepSec", health.FormatDuration(float64(d.SleepSec))), healthInt(d, "calories", d.Calories))
}

// healthCell returns value, or "-" when the row lacks the named JSON field.
func healthCell(d health.DailyHealth, field, value string) string {
	if d.Lacks(field) {
		return "-"
	}

	return value
}

// measured shows a value that is 0 when Connect has none.
func measured(value float64, unit string) string {
	if value == 0 {
		return "-"
	}

	return fmt.Sprintf("%.0f%s", value, unit)
}

func healthInt(d health.DailyHealth, field string, value int) string {
	return healthCell(d, field, strconv.Itoa(value))
}

func (c *Commands) day(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.DayDetail, error) {
		return c.Actions.Day.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDay(d) })
}

func (c *Commands) printDay(d *health.DayDetail) {
	c.Out.Printf("%s: %d heart-rate samples, %d stress samples, %d body-battery samples\n", d.Date, len(d.HeartRate), len(d.Stress), len(d.BodyBattery))

	if s := d.Sleep; s != nil {
		c.Out.Printf("sleep: deep %s, light %s, REM %s, awake %s, score %d %s\n",
			health.FormatDuration(float64(s.DeepSec)), health.FormatDuration(float64(s.LightSec)), health.FormatDuration(float64(s.RemSec)), health.FormatDuration(float64(s.AwakeSec)), s.Score, s.Quality)
	}

	if s := d.SpO2; s != nil {
		c.Out.Printf("SpO2: average %s, lowest %s, during sleep %s\n", measured(s.Average, "%"), measured(s.Lowest, "%"), measured(s.Sleep, "%"))
	}

	if r := d.Respiration; r != nil {
		c.Out.Printf("respiration: %.0f-%.0f breaths/min, waking %s, sleep %s\n", r.Lowest, r.Highest, measured(r.Waking, ""), measured(r.Sleep, ""))
	}

	if len(d.Steps) > 0 {
		total := 0.0
		for _, s := range d.Steps {
			total += s[1]
		}

		c.Out.Printf("steps: %.0f in %d 15-minute blocks\n", total, len(d.Steps))
	}

	if h := d.Hydration; h != nil {
		c.Out.Printf("water: %.0f ml of %.0f ml\n", h.ML, h.GoalML)
	}

	for _, e := range d.Errors {
		c.Out.Println("warning:", e)
	}
}

// daily shows the summaries of the last days, or the history when there are more.
func (c *Commands) daily(ctx context.Context, line *clix.Line) error {
	days := line.Int("days", health.DefaultDays, "days to show")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	read := c.Actions.Daily.Run
	if *days > health.DefaultDays {
		read = c.Actions.History.Run
	}

	rows, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]health.DailyHealth, error) {
		return read(ctx, sess, *days)
	})
	if err != nil {
		return err
	}

	return c.Print(rows, func() {
		c.Out.Printf("%-10s %6s %5s %4s %6s %8s %7s %5s\n", "date", "steps", "goal", "rHR", "stress", "battery", "sleep", "kcal")

		for _, d := range rows {
			c.Out.Printf("%s\n", dailyLine(d))
		}
	})
}
