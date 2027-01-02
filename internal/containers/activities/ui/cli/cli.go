// Package cli offers the activities actions on the command line.
package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions activities.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "activities", Args: "[-n N] [-wait]", Help: "list activities; -wait finishes decoding all files", Run: (*Commands).activities},
		{Name: "activity", Args: "[-export gpx|tcx|csv] [-o OUT] FILE", Help: "one activity with laps and a downsampled track; -export writes the whole track", Run: (*Commands).activity},
		{Name: "analyze history", Args: "[-from DAY] [-to DAY] [-sport SPORT] [-n N] [-connect]", Help: "activities on the watch, kept on this computer, and from Connect", Run: (*Commands).analyzeHistory},
		{Name: "analyze compare", Args: "FILE1 FILE2...", Help: "compare 2 to 5 activities (connect:ID for Connect ones)", Run: (*Commands).analyzeCompare},
		{Name: "analyze similar", Args: "[-n N] [-connect] FILE", Help: "activities of the same sport, distance and duration", Run: (*Commands).analyzeSimilar},
		{Name: "analyze volume", Args: "[-period week|month|range] [-from DAY] [-to DAY] [-count N] [-connect]", Help: "training volume per period with the change from the one before", Run: (*Commands).analyzeVolume},
		{Name: "analyze load", Args: "[-days N] [-rest BPM] [-max BPM] [-threshold BPM] [-connect]", Help: "fitness, fatigue and form from heart-rate training stress", Run: (*Commands).analyzeLoad},
		{Name: "analyze effort", Args: "FILE", Help: "cardiac drift and climbs of a watch activity", Run: (*Commands).analyzeEffort},
		{Name: "analyze strength", Args: "[-exercise NAME] [-connect]", Help: "sets, estimated one-rep max and next weight per exercise", Run: (*Commands).analyzeStrength},
		{Name: "health activities", Args: "[-n N] [-start N] [-from DAY] [-to DAY] [-type KEY] [-search WORDS]", Help: "activities stored in Garmin Connect", Run: (*Commands).connectActivities},
		{Name: "health activity", Args: "ID", Help: "one Connect activity with effort, laps, zones, weather and sets", Run: (*Commands).connectActivity},
		{Name: "health edit", Args: "[-name TEXT] [-description TEXT] [-type KEY] [-rpe EFFORT] [-feel FEEL] ID", Help: "change the given fields of a Connect activity", Run: (*Commands).edit},
		{Name: "health sets", Args: "ID SETS.json", Help: "replace the strength sets of a Connect activity with a JSON list of {category, exercise, reps, weightKg, type, durationSec}", Run: (*Commands).sets},
		{Name: "health rm-activity", Args: "ID", Help: "delete an activity from Garmin Connect", Run: (*Commands).removeActivity},
		{Name: "health import", Args: "FILE", Help: "import a FIT, GPX or TCX file into Garmin Connect", Run: (*Commands).importFile},
		{Name: "health gear", Help: "gear with distance and activity totals", Run: (*Commands).gear},
		{Name: "health gear-link", Args: "[-unlink] GEAR ACTIVITY", Help: "add gear to an activity, or remove it", Run: (*Commands).linkGear},
	}
}

const defaultActivities = 30

func (c *Commands) activities(ctx context.Context, line *clix.Line) error {
	n := line.Int("n", defaultActivities, "how many to show")
	wait := line.Bool("wait", false, "decode every file before answering")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	list, err := c.Actions.ListActivities.Run(ctx, activities.ListQuery{Wait: *wait})
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for i, a := range list.Activities {
			if i >= *n {
				break
			}

			c.Out.Printf("%-28s %-16s %-10s %10s %8s %9s  HR %3s/%3s\n", a.File, startText(a), a.Sport, km(a.DistanceM), duration(a.TimerSec), clix.Measured(float64(a.Calories), " kcal"), beats(a.AvgHR), beats(a.MaxHR))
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
		return refusal.Invalidf("-o needs -export")
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*activities.ActivityDetail, error) {
		return c.Actions.ReadActivity.Run(ctx, sess, words[0], activities.PagePoints)
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() {
		c.Out.Printf("%s %s %s: %s in %s, %s, HR %s avg / %s max, %s up, %d points, %d laps\n",
			d.File, startText(d.ActivitySummary), d.Sport, km(d.DistanceM), duration(d.TimerSec), clix.Measured(float64(d.Calories), " kcal"), beats(d.AvgHR), beats(d.MaxHR), clix.Measured(float64(d.AscentM), " m"), len(d.Points), len(d.Laps))

		for i, l := range d.Laps {
			c.Out.Printf("  lap %2d  %8s  %9s  HR %3s\n", i+1, duration(l.ElapsedSec), km(l.DistanceM), beats(l.AvgHR))
		}
	})
}

// export writes the whole track to a file or to standard output.
func (c *Commands) export(ctx context.Context, name, format, out string) error {
	exp, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*activities.ExportedActivity, error) {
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

func beats(bpm int) string { return clix.Measured(float64(bpm), "") }

func km(meters float64) string {
	if meters == 0 {
		return "-"
	}

	return fmt.Sprintf("%.2f km", meters/1000)
}

func kg(weight float64) string {
	if weight == 0 {
		return "-"
	}

	return fmt.Sprintf("%.1f kg", weight)
}

func duration(sec float64) string {
	if sec == 0 {
		return "-"
	}

	return clix.Duration(sec)
}
