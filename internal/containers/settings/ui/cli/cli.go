// Package cli adapts watch settings Actions to command-line flags and output.
package cli

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"path"
	"strings"
	"text/tabwriter"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Command uses the entry point's output writers and an already leased Session.
// Run never opens, closes or retains the Session.
type Command struct {
	clix.Output

	Actions settings.Actions
}

// Run reads settings or queues one settings-change file for the set subcommand.
func (c *Command) Run(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) > 0 {
		if sub, ok := c.subcommands()[args[0]]; ok {
			return sub(ctx, sess, args[1:])
		}
	}

	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)
	all := fs.Bool("all", false, "include fields without a name or a value")
	find := fs.String("find", "", "show only rows that contain this text, ignoring case")

	if err := clix.ParseFlags(fs, args); err != nil {
		return err
	}

	rows, err := c.Actions.Read.Run(ctx, sess, *find)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, rows)
	}

	tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)
	last := ""

	for _, r := range rows {
		if !*all && *find == "" && r.Hidden {
			continue
		}

		head := fmt.Sprintf("%s[%d]", r.Mesg, r.Index)
		if head != last {
			fmt.Fprintf(tw, "%s\t\t\t\n", head)
			last = head
		}

		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", fieldText(r), valueText(r), r.Type, noteText(r))
	}

	return tw.Flush()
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

// subcommands maps the settings subcommands to their handlers.
func (c *Command) subcommands() map[string]func(context.Context, *watchsession.Session, []string) error {
	return map[string]func(context.Context, *watchsession.Session, []string) error{
		"set":       c.set,
		"screens":   c.screens,
		"snapshot":  c.snapshot,
		"snapshots": func(_ context.Context, _ *watchsession.Session, args []string) error { return c.snapshots(args) },
		"diff":      c.diff,
		"verify":    c.verify,
	}
}

func (c *Command) set(ctx context.Context, sess *watchsession.Session, args []string) error {
	fs := flag.NewFlagSet("settings set", flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)
	dryRun := fs.Bool("dry-run", false, "show the changes and previous values without writing anything")

	if err := clix.ParseFlags(fs, clix.FlagsFirst(fs, args)); err != nil {
		return err
	}

	specs := fs.Args()
	changes := make([]settings.Change, 0, len(specs))

	for _, spec := range specs {
		ch, err := settings.ParseChangeSpec(spec)
		if err != nil {
			return err
		}

		changes = append(changes, ch)
	}

	run := c.Actions.Apply.Run
	if *dryRun {
		run = c.Actions.Apply.Preview
	}

	res, err := run(ctx, sess, changes)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, res)
	}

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

	if res.DryRun {
		c.Out.Printf("%s\n", res.Note)
		return nil
	}

	c.Out.Printf("wrote %s (%d bytes)\n%s\n", res.Path, res.Bytes, res.Note)

	return nil
}

func (c *Command) screens(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) > 1 {
		return clix.UsageErrorf("usage: settings screens [TEXT]")
	}

	profiles, err := c.Actions.Screens.Run(ctx, sess, strings.Join(args, ""))
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, profiles)
	}

	if len(profiles) == 0 {
		c.Out.Printf("no such activity profiles on the watch\n")
		return nil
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

	return nil
}

func (c *Command) snapshot(ctx context.Context, sess *watchsession.Session, args []string) error {
	if err := noArgs("settings snapshot", args); err != nil {
		return err
	}

	snap, err := c.Actions.Snapshot.Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, snap)
	}

	c.Out.Printf("saved snapshot %s (%d files)\n", snap.ID, len(snap.Files))

	return nil
}

// snapshots lists the saved snapshots. It reads only the computer's files.
func (c *Command) snapshots(args []string) error {
	if err := noArgs("settings snapshots", args); err != nil {
		return err
	}

	snaps, err := c.Actions.ListSnapshots.Run()
	if err != nil {
		return err
	}

	if c.JSON {
		if snaps == nil {
			snaps = []settings.Snapshot{}
		}

		return clix.PrintJSON(c.Out, snaps)
	}

	for _, s := range snaps {
		c.Out.Printf("%s  %s  %d files\n", s.ID, s.Created.Local().Format("2006-01-02 15:04:05"), len(s.Files))
	}

	return nil
}

func (c *Command) diff(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) > 2 {
		return clix.UsageErrorf("settings diff takes at most two snapshot ids")
	}

	from, to := "", ""
	if len(args) > 0 {
		from = args[0]
	}

	if len(args) > 1 {
		to = args[1]
	}

	diff, err := c.Actions.Diff.Run(ctx, sess, from, to)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, diff)
	}

	c.Out.Printf("%s -> %s\n", diff.From, diff.To)

	if len(diff.Files) == 0 {
		c.Out.Printf("no differences\n")
		return nil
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

	return tw.Flush()
}

func (c *Command) verify(ctx context.Context, sess *watchsession.Session, args []string) error {
	if err := noArgs("settings verify", args); err != nil {
		return err
	}

	res, err := c.Actions.Verify.Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, res)
	}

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

	return nil
}

func noArgs(command string, args []string) error {
	if len(args) > 0 {
		return clix.UsageErrorf("%s takes no arguments", command)
	}

	return nil
}

func show(v any) string {
	if v == nil {
		return "-"
	}

	return fmt.Sprint(v)
}
