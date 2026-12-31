// Package cli offers the watch settings on the command line.
package cli

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"strings"
	"text/tabwriter"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions settings.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "settings", Args: "[-all] [-find TEXT]", Help: "show watch settings; -all adds fields without a name or a value", Run: (*Commands).read},
		{Name: "settings screens", Args: "[TEXT]", Help: "list the data screens of each activity", Run: (*Commands).screens},
		{Name: "settings set", Args: "[-dry-run] M.F=V...", Help: "change settings, e.g. deviceSettings.backlightMode=manual", Run: (*Commands).set},
		{Name: "settings verify", Help: "check that the watch took the changes after unplugging", Run: (*Commands).verify},
		{Name: "settings snapshot", Help: "save the settings files on the computer", Run: (*Commands).snapshot},
		{Name: "settings snapshots", Help: "list the saved settings files", Run: (*Commands).snapshots},
		{Name: "settings diff", Args: "[FROM [TO]]", Help: "compare snapshots, or the newest snapshot with the watch", Run: (*Commands).diff},
	}
}

func (c *Commands) read(ctx context.Context, line *clix.Line) error {
	all := line.Bool("all", false, "include fields without a name or a value")
	find := line.String("find", "", "show only rows that contain this `TEXT`, ignoring case")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	rows, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]settings.Row, error) {
		return c.Actions.Read.Run(ctx, sess, *find)
	})
	if err != nil {
		return err
	}

	return c.Print(rows, func() { c.printRows(rows, *all || *find != "") })
}

func (c *Commands) printRows(rows []settings.Row, hidden bool) {
	tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)
	last := ""

	for _, r := range rows {
		if r.Hidden && !hidden {
			continue
		}

		head := fmt.Sprintf("%s[%d]", r.Mesg, r.Index)
		if head != last {
			fmt.Fprintf(tw, "%s\t\t\t\n", head)
			last = head
		}

		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", fieldText(r), valueText(r), r.Type, noteText(r))
	}

	_ = tw.Flush() // Out keeps the error
}

// fieldText names the field; an undocumented one also shows the numbers that
// settings set takes for it.
func fieldText(r settings.Row) string {
	if r.Known {
		return r.Field
	}

	return fmt.Sprintf("%s [%d.%d]", r.Field, r.MesgNum, r.FieldNum)
}

// valueText shows the value with its meaning; a list with named elements shows
// only the names, because the numbers would double a long line.
func valueText(r settings.Row) string {
	if r.Value == nil {
		return "-"
	}

	if r.Meaning == "" {
		return fmt.Sprint(r.Value)
	}

	if _, list := r.Raw.([]any); list {
		return r.Meaning
	}

	return fmt.Sprintf("%v (%s)", r.Value, r.Meaning)
}

func noteText(r settings.Row) string {
	note := strings.TrimSpace(r.Units + " " + r.Note)
	if r.Confident == "guess" {
		note = strings.TrimSpace("guess " + note)
	}

	return note
}

func (c *Commands) set(ctx context.Context, line *clix.Line) error {
	dryRun := line.Bool("dry-run", false, "show the changes and previous values without writing anything")

	specs, err := line.Read(1, clix.Any)
	if err != nil {
		return err
	}

	changes := make([]settings.Change, 0, len(specs))

	for _, spec := range specs {
		ch, err := settings.ParseChangeSpec(spec)
		if err != nil {
			return clix.UsageErrorf("%v", err)
		}

		changes = append(changes, ch)
	}

	run := c.Actions.Apply.Run
	if *dryRun {
		run = c.Actions.Apply.Preview
	}

	res, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*settings.ApplyResult, error) {
		return run(ctx, sess, changes)
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() { c.printApplied(res) })
}

func (c *Commands) printApplied(res *settings.ApplyResult) {
	for _, ch := range res.Changes {
		c.Out.Printf("%s.%s", ch.Mesg, ch.Field)

		if ch.ArrayIndex != nil {
			c.Out.Printf("[%d]", *ch.ArrayIndex)
		}

		c.Out.Printf(": %v -> %v (raw %d)", ch.Previous, ch.Value, ch.Raw)

		if ch.AlreadySet {
			c.Out.Printf(" already set")
		}

		c.Out.Printf("\n")
	}

	if !res.DryRun {
		c.Out.Printf("wrote %s (%d bytes)\n", res.Path, res.Bytes)
	}

	c.Out.Printf("%s\n", res.Note)
}

func (c *Commands) screens(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 1)
	if err != nil {
		return err
	}

	profiles, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]settings.ActivityProfile, error) {
		return c.Actions.Screens.Run(ctx, sess, strings.Join(words, ""))
	})
	if err != nil {
		return err
	}

	return c.Print(profiles, func() { c.printProfiles(profiles) })
}

func (c *Commands) printProfiles(profiles []settings.ActivityProfile) {
	if len(profiles) == 0 {
		c.Out.Printf("no such activity profiles on the watch\n")
	}

	for _, p := range profiles {
		c.Out.Printf("%s  (%s)\n", cmp.Or(p.Name, p.File), cmp.Or(p.Error, p.File))

		for _, s := range p.Screens {
			state := "on"
			if !s.On {
				state = "off"
			}

			c.Out.Printf("  %-3s  %-18s %s\n", state, s.Kind, strings.Join(s.Fields, ", "))
		}
	}
}

func (c *Commands) snapshot(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	snap, err := c.Manager.Use(ctx, c.Actions.Snapshot.Run)
	if err != nil {
		return err
	}

	return c.Print(snap, func() { c.Out.Printf("saved snapshot %s (%d files)\n", snap.ID, len(snap.Files)) })
}

// snapshots reads only the computer's files.
func (c *Commands) snapshots(_ context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	snaps, err := c.Actions.ListSnapshots.Run()
	if err != nil {
		return err
	}

	if snaps == nil {
		snaps = []settings.Snapshot{}
	}

	return c.Print(snaps, func() {
		for _, s := range snaps {
			c.Out.Printf("%s  %s  %d files\n", s.ID, s.Created.Local().Format("2006-01-02 15:04:05"), len(s.Files))
		}
	})
}

func (c *Commands) diff(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 2)
	if err != nil {
		return err
	}

	var from, to string
	if len(words) > 0 {
		from = words[0]
	}

	if len(words) > 1 {
		to = words[1]
	}

	diff, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*settings.SnapshotDiff, error) {
		return c.Actions.Diff.Run(ctx, sess, from, to)
	})
	if err != nil {
		return err
	}

	return c.Print(diff, func() { c.printDiff(diff) })
}

func (c *Commands) printDiff(diff *settings.SnapshotDiff) {
	c.Out.Printf("%s -> %s\n", diff.From, diff.To)

	if len(diff.Files) == 0 {
		c.Out.Printf("no differences\n")
	}

	for _, f := range diff.Files {
		c.Out.Printf("%s %s (%d -> %d bytes)\n", f.Change, f.Path, f.Before, f.After)
	}

	tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)

	for _, d := range diff.Fields {
		where := fmt.Sprintf("%s %d[%d].%d", path.Base(d.File), d.MesgNum, d.Index, d.FieldNum)
		name := fmt.Sprintf("%s[%d].%s", d.Mesg, d.Index, d.Field)

		if d.Element != nil {
			where += fmt.Sprintf("[%d]", *d.Element)
			name += fmt.Sprintf("[%d]", *d.Element)
		}

		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s -> %s\n", where, name, d.Change, show(d.Before), show(d.After))
	}

	_ = tw.Flush() // Out keeps the error
}

func (c *Commands) verify(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	res, err := c.Manager.Use(ctx, c.Actions.Verify.Run)
	if err != nil {
		return err
	}

	return c.Print(res, func() { c.printVerified(res) })
}

func (c *Commands) printVerified(res *settings.VerifyResult) {
	for _, p := range res.Plans {
		c.Out.Printf("%s %s\n", p.Applied, p.Path)

		for _, ch := range p.Changes {
			field := ch.Mesg + "." + ch.Field
			if ch.ArrayIndex != nil {
				field += fmt.Sprintf("[%d]", *ch.ArrayIndex)
			}

			c.Out.Printf("  %s: %s (wanted %v, watch has %s)\n", field, ch.Status, ch.Value, show(ch.Current))
		}
	}

	c.Out.Printf("%s\n", res.Note)
}

func show(v any) string {
	if v == nil {
		return "-"
	}

	return fmt.Sprint(v)
}
