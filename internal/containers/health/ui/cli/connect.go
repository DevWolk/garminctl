package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *Commands) connectActivities(ctx context.Context, line *clix.Line) error {
	q := health.ConnectQuery{}
	line.IntVar(&q.Limit, "n", 0, "how many to show (default 20, at most 100)")
	line.IntVar(&q.Start, "start", 0, "skip this many of the newest")
	line.StringVar(&q.From, "from", "", "first `DAY`, YYYY-MM-DD")
	line.StringVar(&q.To, "to", "", "last `DAY`, YYYY-MM-DD")
	line.StringVar(&q.Type, "type", "", "`KEY` of a Connect activity type")
	line.StringVar(&q.Search, "search", "", "`WORDS` in the name")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	list, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]health.ConnectActivity, error) {
		return c.Actions.ConnectActivities.Run(ctx, sess, q)
	})
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for _, a := range list {
			c.Out.Printf("%-12d %-19s %-20s %7.2f km %8s %5.0f kcal  %s\n", a.ID, a.Start, a.Type, a.DistanceM/1000, health.FormatDuration(a.DurationSec), a.Calories, a.Name)
		}
	})
}

func (c *Commands) connectActivity(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ConnectActivityDetail, error) {
		return c.Actions.ConnectActivity.Run(ctx, sess, id)
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDetail(d) })
}

func (c *Commands) printDetail(d *health.ConnectActivityDetail) {
	c.Out.Printf("%d %s %s %s: %.2f km in %s, %.0f kcal, HR %.0f avg / %.0f max\n", d.ID, d.Start, d.Type, d.Name, d.DistanceM/1000, health.FormatDuration(d.DurationSec), d.Calories, d.AvgHR, d.MaxHR)

	if d.AerobicEffect > 0 || d.TrainingLoad > 0 {
		c.Out.Printf("training effect %.1f aerobic / %.1f anaerobic %s, load %.0f\n", d.AerobicEffect, d.AnaerobicEffect, d.EffectLabel, d.TrainingLoad)
	}

	if d.RPE > 0 || d.Feel != "" {
		c.Out.Printf("effort %d/10, feel %s\n", d.RPE, d.Feel)
	}

	for _, l := range d.Laps {
		c.Out.Printf("  lap %2d  %8s  %6.2f km  HR %3.0f\n", l.Index, health.FormatDuration(l.DurationSec), l.DistanceM/1000, l.AvgHR)
	}

	for _, z := range d.HRZones {
		c.Out.Printf("  zone %d from %3d bpm  %s\n", z.Zone, z.LowBpm, health.FormatDuration(z.Sec))
	}

	for _, s := range d.Sets {
		c.Out.Printf("  %-6s %-32s %3d x %5.1f kg  %s\n", s.Type, s.Exercise, s.Reps, s.WeightKg, health.FormatDuration(s.DurationSec))
	}

	for _, e := range d.Errors {
		c.Out.Println("warning:", e)
	}
}

func (c *Commands) edit(ctx context.Context, line *clix.Line) error {
	name := line.String("name", "", "new name, a `TEXT`")
	desc := line.String("description", "", "new description, a `TEXT`")
	typ := line.String("type", "", "`KEY` of a Connect activity type")
	rpe := line.Int("rpe", 0, "perceived `EFFORT`, 1 to 10")
	feel := line.String("feel", "", "`FEEL`: normal, weak, very weak, strong or very strong")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	change := health.ActivityChange{Type: *typ, Feel: *feel}

	line.Visit(func(f *flag.Flag) { // an empty text clears the field, a missing flag keeps it
		switch f.Name {
		case "name":
			change.Name = name
		case "description":
			change.Description = desc
		case "rpe":
			change.RPE = rpe
		}
	})

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ConnectActivityDetail, error) {
		return c.Actions.UpdateActivity.Run(ctx, sess, id, change)
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDetail(d) })
}

func (c *Commands) sets(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, 2)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	data, err := os.ReadFile(words[1])
	if err != nil {
		return err
	}

	var sets []health.SetSpec
	if err := json.Unmarshal(data, &sets); err != nil {
		return fmt.Errorf("%s: %w", words[1], err)
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ConnectActivityDetail, error) {
		return c.Actions.SetExercises.Run(ctx, sess, id, sets)
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDetail(d) })
}

func (c *Commands) removeActivity(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	act, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.ConnectActivity, error) {
		return c.Actions.DeleteActivity.Run(ctx, sess, id)
	})
	if err != nil {
		return err
	}

	return c.Print(act, func() { c.Out.Printf("deleted %d %s %s from Garmin Connect\n", act.ID, act.Start, act.Name) })
}

func (c *Commands) importFile(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(words[0])
	if err != nil {
		return err
	}

	out, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.Imported, error) {
		return c.Actions.Import.Run(ctx, sess, filepath.Base(words[0]), data)
	})
	if err != nil {
		return err
	}

	return c.Print(out, func() {
		switch {
		case out.Duplicate:
			c.Out.Printf("%s: Garmin Connect already has this activity\n", out.File)
		case len(out.Activities) > 0:
			c.Out.Printf("%s: imported as activity %v\n", out.File, out.Activities)
		default:
			c.Out.Printf("%s: %s\n", out.File, out.Messages)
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
		return clix.UsageErrorf("%q is not a number of millilitres", words[0])
	}

	date := ""
	if len(words) > 1 {
		date = words[1]
	}

	h, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.Hydration, error) {
		return c.Actions.LogHydration.Run(ctx, sess, ml, date, time.Time{})
	})
	if err != nil {
		return err
	}

	return c.Print(h, func() { c.Out.Printf("%s: %.0f ml of %.0f ml\n", h.Date, h.ML, h.GoalML) })
}

func (c *Commands) weighIns(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	list, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]health.WeighIn, error) {
		return c.Actions.WeighIns.Run(ctx, sess, words[0])
	})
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

	w, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*health.WeighIn, error) {
		return c.Actions.DeleteWeighIn.Run(ctx, sess, words[0], id)
	})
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

	goals, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]any, error) {
		return c.Actions.Goals.Run(ctx, sess, status)
	})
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

	out, err := c.Manager.Use(ctx, c.Actions.Challenges.Run)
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

func (c *Commands) gear(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	gear, err := c.Manager.Use(ctx, c.Actions.Gear.Run)
	if err != nil {
		return err
	}

	return c.Print(gear, func() {
		for _, g := range gear {
			c.Out.Printf("%-36s %-24s %-10s %-8s %8.1f km of %.0f  %d activities\n", g.ID, g.Name, g.Type, g.Status, g.DistanceKm, g.MaxKm, g.Activities)
		}
	})
}

func (c *Commands) linkGear(ctx context.Context, line *clix.Line) error {
	unlink := line.Bool("unlink", false, "remove the gear from the activity")

	words, err := line.Read(2, 2)
	if err != nil {
		return err
	}

	gear := words[0]

	id, err := clix.ID(words[1])
	if err != nil {
		return err
	}

	_, err = c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, c.Actions.LinkGear.Run(ctx, sess, gear, id, *unlink)
	})
	if err != nil {
		return err
	}

	verb := "linked to"
	if *unlink {
		verb = "unlinked from"
	}

	c.Out.Printf("gear %s %s activity %d\n", gear, verb, id)

	return nil
}
