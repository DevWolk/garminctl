// Package cli offers the health actions on the command line.
package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Actions health.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "health", Args: "[-days N]", Help: "daily health from Garmin Connect", Run: (*Commands).daily},
		{Name: "health day", Args: "DAY", Help: "intraday heart rate, stress, body battery, SpO2, respiration, steps, sleep and water", Run: (*Commands).day},
		{Name: "health history", Args: "[DAYS]", Help: "health history for up to a year", Run: (*Commands).history},
		{Name: "health extras", Help: "fitness metrics, records, badges and weight history", Run: (*Commands).extras},
		{Name: "health weight", Args: "KG", Help: "log a weigh-in in Garmin Connect", Run: (*Commands).weight},
		{Name: "health weigh-ins", Args: "DAY", Help: "a day's weight entries with their ids", Run: (*Commands).weighIns},
		{Name: "health rm-weight", Args: "DAY ID", Help: "delete a weight entry from Garmin Connect", Run: (*Commands).removeWeight},
		{Name: "health water", Args: "ML [DAY]", Help: "add water to a day's intake (negative takes it away)", Run: (*Commands).water},
		{Name: "health goals", Args: "[STATUS]", Help: "Connect goals: active, future or past", Run: (*Commands).goals},
		{Name: "health challenges", Help: "badge, ad hoc and virtual challenges", Run: (*Commands).challenges},
	}
}

const (
	defaultHistory = 90
	maxBadgesShown = 10
)

func (c *Commands) extras(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	x, err := c.Actions.Extras.Run(ctx, health.AllExtras...)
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
		c.Out.Printf("fitness age %.0f (chronological %s)\n", x.FitnessAge, clix.Measured(float64(x.ChronologicalAge), ""))
	}

	if x.HRV != nil {
		c.Out.Printf("HRV last night %s, weekly %s, %s\n", clix.Measured(float64(x.HRV.LastNight), " ms"), clix.Measured(float64(x.HRV.WeeklyAvg), " ms"), x.HRV.Status)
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
		return refusal.Invalidf("%q is not a number of kilograms", words[0])
	}

	if err := c.Actions.LogWeight.Run(ctx, kg, time.Time{}); err != nil {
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
			return refusal.Invalidf("%q is not a number of days", words[0])
		}
	}

	rows, err := c.Actions.History.Run(ctx, days)
	if err != nil {
		return err
	}

	return c.Print(rows, func() {
		for _, r := range rows {
			c.Out.Printf("%s\n", historyLine(r))
		}
	})
}

// historyLine formats one history row; a field without a value prints as "-", and
// what could not be read follows the values.
func historyLine(r health.DailyHealth) string {
	line := fmt.Sprintf("%s steps %6s  rhr %3s  stress %3s  bb %s  sleep %s  %s", r.Date, cell(r.Steps), cell(r.RestingHR), cell(r.AvgStress), battery(r, "%3d-%3d"), clock(r.SleepSec), r.Error)

	return strings.TrimRight(line, " ")
}

// dailyLine formats one row of the daily table with the same rules.
func dailyLine(d health.DailyHealth) string {
	line := fmt.Sprintf("%-10s %6s %5s %4s %6s %7s %7s %5s  %s", d.Date, cell(d.Steps), cell(d.StepGoal), cell(d.RestingHR), cell(d.AvgStress), battery(d, "%3d-%-3d"), clock(d.SleepSec), cell(d.Calories), d.Error)

	return strings.TrimRight(line, " ")
}

func cell(value *int) string {
	if value == nil {
		return "-"
	}

	return strconv.Itoa(*value)
}

func battery(d health.DailyHealth, format string) string {
	if d.BodyBatteryLow == nil || d.BodyBatteryHigh == nil {
		return "-"
	}

	return fmt.Sprintf(format, *d.BodyBatteryLow, *d.BodyBatteryHigh)
}

func clock(sec *int) string {
	if sec == nil {
		return "-"
	}

	return clix.Duration(float64(*sec))
}

func (c *Commands) day(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	d, err := c.Actions.Day.Run(ctx, words[0], health.AllMeasures...)
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDay(d) })
}

func (c *Commands) printDay(d *health.Day) {
	c.Out.Printf("%s: heart rate %s, stress %s, body battery %s\n", d.Date, span(d.HeartRate), span(d.Stress), span(d.BodyBattery))

	if s := d.Sleep; s != nil {
		c.Out.Printf("sleep %s: deep %s, light %s, REM %s, awake %s, score %s %s\n", clock(&s.TotalSec), clock(s.DeepSec), clock(s.LightSec), clock(s.RemSec), clock(s.AwakeSec), cell(s.Score), s.Quality)
	}

	if s := d.SpO2; s != nil {
		c.Out.Printf("SpO2: average %s, lowest %s, during sleep %s\n", clix.Measured(s.Average, "%"), clix.Measured(s.Lowest, "%"), clix.Measured(s.Sleep, "%"))
	}

	if r := d.Respiration; r != nil {
		c.Out.Printf("respiration: %s-%.0f breaths/min, waking %s, sleep %s\n", clix.Measured(r.Lowest, ""), r.Highest, clix.Measured(r.Waking, ""), clix.Measured(r.Sleep, ""))
	}

	if d.Steps > 0 {
		c.Out.Printf("steps: %d\n", d.Steps)
	}

	if h := d.Hydration; h != nil {
		c.Out.Printf("water: %s\n", water(h))
	}

	for _, e := range d.Errors {
		c.Out.Println("warning:", e)
	}
}

func water(h *health.Hydration) string {
	logged := "nothing logged"
	if h.ML != nil {
		logged = fmt.Sprintf("%.0f ml", *h.ML)
	}

	return logged + ", goal " + clix.Measured(h.GoalML, " ml")
}

func span(s *health.Span) string {
	if s == nil {
		return "-"
	}

	return fmt.Sprintf("%.0f-%.0f (average %.0f)", s.Lowest, s.Highest, s.Average)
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

	rows, err := read(ctx, *days)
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

func (c *Commands) water(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 2)
	if err != nil {
		return err
	}

	ml, err := strconv.ParseFloat(words[0], 64)
	if err != nil {
		return refusal.Invalidf("%q is not a number of millilitres", words[0])
	}

	date := ""
	if len(words) > 1 {
		date = words[1]
	}

	h, err := c.Actions.LogHydration.Run(ctx, ml, date, time.Time{})
	if err != nil {
		return err
	}

	return c.Print(h, func() { c.Out.Printf("%s: %s\n", h.Date, water(h)) })
}

func (c *Commands) weighIns(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	list, err := c.Actions.WeighIns.Run(ctx, words[0])
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for _, w := range list {
			c.Out.Printf("%-12d %s %5s %6.2f kg  %s\n", w.ID, w.Date, w.Time, w.Kg, w.Source)
		}
	})
}

func (c *Commands) removeWeight(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, 2)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[1])
	if err != nil {
		return err
	}

	w, err := c.Actions.DeleteWeighIn.Run(ctx, words[0], id)
	if err != nil {
		return err
	}

	return c.Print(w, func() { c.Out.Printf("deleted %s %s %.2f kg from Garmin Connect\n", w.Date, w.Time, w.Kg) })
}

func (c *Commands) goals(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 1)
	if err != nil {
		return err
	}

	status := ""
	if len(words) > 0 {
		status = words[0]
	}

	goals, err := c.Actions.Goals.Run(ctx, status)
	if err != nil {
		return err
	}

	if !c.JSON && len(goals) == 0 {
		c.Out.Println("no goals")
		return nil
	}

	return clix.PrintJSON(c.Out, goals)
}

func (c *Commands) challenges(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	out, err := c.Actions.Challenges.Run(ctx)
	if err != nil {
		return err
	}

	return c.Print(out, func() {
		for _, ch := range out.Challenges {
			standing := fmt.Sprintf("%.0f/%.0f %s", ch.Progress, ch.Target, ch.Unit)
			if ch.Players > 0 {
				standing = fmt.Sprintf("rank %d of %d", ch.Rank, ch.Players)
			}

			if ch.Premium {
				standing += "  (Garmin Connect+)"
			}

			c.Out.Printf("%-8s %-12s %-40s %s..%s  %s\n", ch.Kind, ch.Status, ch.Name, ch.Start, ch.End, standing)
		}

		for _, e := range out.Errors {
			c.Out.Println("warning:", e)
		}
	})
}
