package cli

import (
	"cmp"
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
	"github.com/DevWolk/garminctl/internal/ship/refusal"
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

	list, err := c.Actions.ConnectActivities.Run(ctx, q)
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for _, a := range list {
			c.Out.Printf("%-12d %-19s %-20s %10s %8s %10s  %s\n", a.ID, a.Start, a.Type, km(a.DistanceM), duration(a.DurationSec), measured(a.Calories, " kcal"), a.Name)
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

	d, err := c.Actions.ConnectActivity.Run(ctx, id)
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDetail(d) })
}

func (c *Commands) printDetail(d *health.ConnectActivityDetail) {
	c.Out.Printf("%d %s %s %s: %s in %s, %s, HR %s avg / %s max\n", d.ID, d.Start, d.Type, d.Name, km(d.DistanceM), duration(d.DurationSec), measured(d.Calories, " kcal"), measured(d.AvgHR, ""), measured(d.MaxHR, ""))

	if d.AerobicEffect > 0 || d.TrainingLoad > 0 {
		c.Out.Printf("training effect %.1f aerobic / %.1f anaerobic %s, load %.0f\n", d.AerobicEffect, d.AnaerobicEffect, d.EffectLabel, d.TrainingLoad)
	}

	if d.RPE > 0 || d.Feel != "" {
		c.Out.Printf("effort %s, feel %s\n", measured(float64(d.RPE), "/10"), cmp.Or(d.Feel, "-"))
	}

	for _, l := range d.Laps {
		c.Out.Printf("  lap %2d  %8s  %9s  HR %3s\n", l.Index, duration(l.DurationSec), km(l.DistanceM), measured(l.AvgHR, ""))
	}

	for _, z := range d.HRZones {
		c.Out.Printf("  zone %d from %3d bpm  %s\n", z.Zone, z.LowBpm, health.FormatDuration(z.Sec))
	}

	for _, s := range d.Sets {
		c.Out.Printf("  %-6s %-32s %3s x %8s  %s\n", s.Type, s.Exercise, measured(float64(s.Reps), ""), kg(s.WeightKg), duration(s.DurationSec))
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

	d, err := c.Actions.UpdateActivity.Run(ctx, id, change)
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
		return refusal.Invalidf("%s: %w", words[1], err)
	}

	d, err := c.Actions.SetExercises.Run(ctx, id, sets)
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

	act, err := c.Actions.DeleteActivity.Run(ctx, id)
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

	out, err := c.Actions.Import.Run(ctx, filepath.Base(words[0]), data)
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

func (c *Commands) gear(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	gear, err := c.Actions.Gear.Run(ctx)
	if err != nil {
		return err
	}

	return c.Print(gear, func() {
		for _, g := range gear {
			c.Out.Println(gearLine(g))
		}
	})
}

func gearLine(g health.Gear) string {
	use := fmt.Sprintf("%8.1f km of %.0f  %d activities", g.DistanceKm, g.MaxKm, g.Activities)
	if g.StatsMissing {
		use = "       -"
	}

	return fmt.Sprintf("%-36s %-24s %-10s %-8s %s", g.ID, g.Name, g.Type, g.Status, use)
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

	if err := c.Actions.LinkGear.Run(ctx, gear, id, *unlink); err != nil {
		return err
	}

	verb := "linked to"
	if *unlink {
		verb = "unlinked from"
	}

	c.Out.Printf("gear %s %s activity %d\n", gear, verb, id)

	return nil
}
