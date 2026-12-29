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

const connectUsage = `usage: health activities [-n N] [-start N] [-from DAY] [-to DAY] [-type KEY] [-search WORDS]
       health activity ID
       health edit ID [-name TEXT] [-description TEXT] [-type KEY] [-rpe 1-10] [-feel FEEL]
       health sets ID SETS.json
       health rm-activity ID
       health import FILE.fit|gpx|tcx
       health water ML [DAY]
       health weigh-ins DAY
       health rm-weight DAY ID
       health goals [active|future|past]
       health challenges
       health gear
       health gear-link [-unlink] GEAR ACTIVITY`

// connect runs the Garmin Connect subcommands of health; ok is false for
// an unknown subcommand.
func (c *Command) connect(ctx context.Context, sess *watchsession.Session, sub string, args []string) (bool, error) {
	run, ok := map[string]func(context.Context, *watchsession.Session, []string) error{
		"activities":  c.connectActivities,
		"activity":    c.connectActivity,
		"edit":        c.connectEdit,
		"sets":        c.connectSets,
		"rm-activity": c.connectDelete,
		"import":      c.connectImport,
		"water":       c.water,
		"weigh-ins":   c.weighIns,
		"rm-weight":   c.deleteWeighIn,
		"goals":       c.goals,
		"challenges":  c.challenges,
		"gear":        c.gear,
		"gear-link":   c.gearLink,
	}[sub]
	if !ok {
		return false, nil
	}

	return true, run(ctx, sess, args)
}

func (c *Command) print(v any, text func()) error {
	if c.JSON {
		return clix.PrintJSON(c.Out, v)
	}

	text()

	return nil
}

func idArg(args []string, i int) (int64, error) {
	if len(args) <= i {
		return 0, clix.UsageErrorf("%s", connectUsage)
	}

	id, err := strconv.ParseInt(args[i], 10, 64)
	if err != nil || id <= 0 {
		return 0, clix.UsageErrorf("%q is not a Garmin Connect id", args[i])
	}

	return id, nil
}

func (c *Command) connectActivities(ctx context.Context, sess *watchsession.Session, args []string) error {
	fs := flag.NewFlagSet("health activities", flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)

	q := health.ConnectQuery{}
	fs.IntVar(&q.Limit, "n", 0, "how many to show (default 20, at most 100)")
	fs.IntVar(&q.Start, "start", 0, "skip this many of the newest")
	fs.StringVar(&q.From, "from", "", "first day, YYYY-MM-DD")
	fs.StringVar(&q.To, "to", "", "last day, YYYY-MM-DD")
	fs.StringVar(&q.Type, "type", "", "Connect activity type key")
	fs.StringVar(&q.Search, "search", "", "words in the name")

	if err := clix.ParseFlags(fs, args); err != nil {
		return err
	}

	list, err := c.Actions.ConnectActivities.Run(ctx, sess, q)
	if err != nil {
		return err
	}

	return c.print(list, func() {
		for _, a := range list {
			c.Out.Printf("%-12d %-19s %-20s %7.2f km %8s %5.0f kcal  %s\n", a.ID, a.Start, a.Type, a.DistanceM/1000, health.FormatDuration(a.DurationSec), a.Calories, a.Name)
		}
	})
}

func (c *Command) connectActivity(ctx context.Context, sess *watchsession.Session, args []string) error {
	id, err := idArg(args, 0)
	if err != nil {
		return err
	}

	d, err := c.Actions.ConnectActivity.Run(ctx, sess, id)
	if err != nil {
		return err
	}

	return c.print(d, func() { c.printDetail(d) })
}

func (c *Command) printDetail(d *health.ConnectActivityDetail) {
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

func (c *Command) connectEdit(ctx context.Context, sess *watchsession.Session, args []string) error {
	fs := flag.NewFlagSet("health edit", flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)
	name := fs.String("name", "", "new name")
	desc := fs.String("description", "", "new description")
	typ := fs.String("type", "", "Connect activity type key")
	rpe := fs.Int("rpe", 0, "perceived effort 1-10")
	feel := fs.String("feel", "", "normal, weak, very weak, strong or very strong")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	id, err := idArg(fs.Args(), 0)
	if err != nil {
		return err
	}

	ch := health.ActivityChange{Type: *typ, Feel: *feel}

	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			ch.Name = name
		case "description":
			ch.Description = desc
		case "rpe":
			ch.RPE = rpe
		}
	})

	d, err := c.Actions.UpdateActivity.Run(ctx, sess, id, ch)
	if err != nil {
		return err
	}

	return c.print(d, func() { c.printDetail(d) })
}

func (c *Command) connectSets(ctx context.Context, sess *watchsession.Session, args []string) error {
	id, err := idArg(args, 0)
	if err != nil {
		return err
	}

	if len(args) != 2 {
		return clix.UsageErrorf("usage: health sets ID SETS.json  (a JSON list of {category, exercise, reps, weightKg, type, durationSec})")
	}

	data, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}

	var sets []health.SetSpec
	if err := json.Unmarshal(data, &sets); err != nil {
		return fmt.Errorf("%s: %w", args[1], err)
	}

	d, err := c.Actions.SetExercises.Run(ctx, sess, id, sets)
	if err != nil {
		return err
	}

	return c.print(d, func() { c.printDetail(d) })
}

func (c *Command) connectDelete(ctx context.Context, sess *watchsession.Session, args []string) error {
	id, err := idArg(args, 0)
	if err != nil {
		return err
	}

	act, err := c.Actions.DeleteActivity.Run(ctx, sess, id)
	if err != nil {
		return err
	}

	return c.print(act, func() { c.Out.Printf("deleted %d %s %s from Garmin Connect\n", act.ID, act.Start, act.Name) })
}

func (c *Command) connectImport(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) != 1 {
		return clix.UsageErrorf("usage: health import FILE.fit|gpx|tcx")
	}

	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}

	out, err := c.Actions.Import.Run(ctx, sess, filepath.Base(args[0]), data)
	if err != nil {
		return err
	}

	return c.print(out, func() {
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

func (c *Command) water(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return clix.UsageErrorf("usage: health water ML [YYYY-MM-DD]")
	}

	ml, err := strconv.ParseFloat(args[0], 64)
	if err != nil {
		return clix.UsageErrorf("%q is not a number of millilitres", args[0])
	}

	date := ""
	if len(args) == 2 {
		date = args[1]
	}

	h, err := c.Actions.LogHydration.Run(ctx, sess, ml, date, time.Time{})
	if err != nil {
		return err
	}

	return c.print(h, func() { c.Out.Printf("%s: %.0f ml of %.0f ml\n", h.Date, h.ML, h.GoalML) })
}

func (c *Command) weighIns(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) != 1 {
		return clix.UsageErrorf("usage: health weigh-ins YYYY-MM-DD")
	}

	list, err := c.Actions.WeighIns.Run(ctx, sess, args[0])
	if err != nil {
		return err
	}

	return c.print(list, func() {
		for _, w := range list {
			c.Out.Printf("%-12d %s %5s %6.2f kg  %s\n", w.ID, w.Date, w.Time, w.Kg, w.Source)
		}
	})
}

func (c *Command) deleteWeighIn(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) != 2 {
		return clix.UsageErrorf("usage: health rm-weight YYYY-MM-DD ID  (ids from health weigh-ins)")
	}

	id, err := idArg(args, 1)
	if err != nil {
		return err
	}

	w, err := c.Actions.DeleteWeighIn.Run(ctx, sess, args[0], id)
	if err != nil {
		return err
	}

	return c.print(w, func() { c.Out.Printf("deleted %s %s %.2f kg from Garmin Connect\n", w.Date, w.Time, w.Kg) })
}

func (c *Command) goals(ctx context.Context, sess *watchsession.Session, args []string) error {
	status := ""
	if len(args) > 0 {
		status = args[0]
	}

	goals, err := c.Actions.Goals.Run(ctx, sess, status)
	if err != nil {
		return err
	}

	if !c.JSON && len(goals) == 0 {
		c.Out.Println("no goals")
		return nil
	}

	return clix.PrintJSON(c.Out, goals)
}

func (c *Command) challenges(ctx context.Context, sess *watchsession.Session, _ []string) error {
	out, err := c.Actions.Challenges.Run(ctx, sess)
	if err != nil {
		return err
	}

	return c.print(out, func() {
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

func (c *Command) gear(ctx context.Context, sess *watchsession.Session, _ []string) error {
	gear, err := c.Actions.Gear.Run(ctx, sess)
	if err != nil {
		return err
	}

	return c.print(gear, func() {
		for _, g := range gear {
			c.Out.Printf("%-36s %-24s %-10s %-8s %8.1f km of %.0f  %d activities\n", g.ID, g.Name, g.Type, g.Status, g.DistanceKm, g.MaxKm, g.Activities)
		}
	})
}

func (c *Command) gearLink(ctx context.Context, sess *watchsession.Session, args []string) error {
	fs := flag.NewFlagSet("health gear-link", flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)
	unlink := fs.Bool("unlink", false, "remove the gear from the activity")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	if fs.NArg() != 2 {
		return clix.UsageErrorf("usage: health gear-link [-unlink] GEAR ACTIVITY")
	}

	id, err := idArg(fs.Args(), 1)
	if err != nil {
		return err
	}

	if err := c.Actions.LinkGear.Run(ctx, sess, fs.Arg(0), id, *unlink); err != nil {
		return err
	}

	verb := "linked to"
	if *unlink {
		verb = "unlinked from"
	}

	c.Out.Printf("gear %s %s activity %d\n", fs.Arg(0), verb, id)

	return nil
}
