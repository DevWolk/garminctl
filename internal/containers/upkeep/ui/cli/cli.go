// Package cli adapts upkeep Actions to the upkeep command.
package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Command receives output writers and configuration from the entry point.
type Command struct {
	Out       *clix.Printer
	JSON      bool
	Satellite upkeep.SatelliteConfig
	CacheDir  string
}

const usage = "usage: upkeep crashes | upkeep storage | upkeep free-space [-dry-run] | upkeep satellite [update]"

// Run handles the upkeep subcommands within an already held Session.
func (c *Command) Run(ctx context.Context, sess *watchsession.Session, args []string) error {
	switch strings.Join(args, " ") {
	case "crashes":
		return c.crashes(ctx, sess)
	case "storage":
		return c.storage(ctx, sess)
	case "free-space":
		return c.freeSpace(ctx, sess)
	case "free-space -dry-run":
		return c.dumps(ctx, sess)
	case "satellite":
		return c.satellite(ctx, sess)
	case "satellite update":
		return c.satelliteUpdate(ctx, sess)
	}

	return clix.UsageErrorf(usage)
}

func (c *Command) crashes(ctx context.Context, sess *watchsession.Session) error {
	r, err := (upkeep.CrashesAction{}).Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, r)
	}

	if len(r.Crashes) == 0 {
		c.Out.Println("The error log is empty.")
	}

	for _, x := range r.Crashes {
		t := x.Time
		if t == "" {
			t = "time unknown"
		}

		c.Out.Printf("%-20s %-24s software %-8s x%d\n", t, x.Cause, x.SoftwareVersion, x.Count)
	}

	for _, f := range r.Files {
		c.Out.Printf("file  %-48s %10d  %s\n", f.Path, f.Size, f.Kind)
	}

	c.notes(r.Notes)

	return nil
}

func (c *Command) storage(ctx context.Context, sess *watchsession.Session) error {
	st, err := (upkeep.StorageAction{}).Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, st)
	}

	if st.CapacityBytes > 0 {
		c.Out.Printf("capacity %s, free %s\n", mib(int64(st.CapacityBytes)), mib(int64(st.FreeBytes))) //nolint:gosec // watch capacities are far below 2^63
	}

	for _, k := range st.Kinds {
		c.Out.Printf("%-11s %10s  %d files\n", k.Kind, mib(k.Bytes), k.Files)
	}

	c.printDumps(st.Dumps, st.RemovableBytes)
	c.notes(st.Notes)

	return nil
}

func (c *Command) dumps(ctx context.Context, sess *watchsession.Session) error {
	d, err := (upkeep.FreeSpaceAction{}).Preview(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, d)
	}

	c.printDumps(d.Dumps, d.RemovableBytes)
	c.notes(d.Notes)

	return nil
}

func (c *Command) printDumps(dumps []upkeep.Dump, removable int64) {
	for _, d := range dumps {
		state := "kept"

		switch {
		case d.Newest:
			state = "newest, kept"
		case d.Removable:
			state = "removable"
		}

		c.Out.Printf("dump  %-40s %10s  %s  %s\n", d.Path, mib(d.Size), d.Modified, state)
	}

	if removable > 0 {
		c.Out.Printf("upkeep free-space copies the removable dumps to the computer and frees %s.\n", mib(removable))
	}
}

func (c *Command) freeSpace(ctx context.Context, sess *watchsession.Session) error {
	freed, err := (upkeep.FreeSpaceAction{CacheDir: c.CacheDir}).Run(ctx, sess)
	if freed == nil {
		return err
	}

	if c.JSON {
		if perr := clix.PrintJSON(c.Out, freed); perr != nil {
			return perr
		}

		return err
	}

	for _, d := range freed.Removed {
		c.Out.Printf("removed %s (%s)\n", d.Path, mib(d.Size))
	}

	if freed.CopiedTo != "" {
		c.Out.Printf("copies in %s; freed %s\n", freed.CopiedTo, mib(freed.FreedBytes))
	} else {
		c.Out.Println("Nothing to remove.")
	}

	c.notes(freed.Notes)

	return err
}

func (c *Command) satellite(ctx context.Context, sess *watchsession.Session) error {
	st, err := (upkeep.SatelliteStatusAction{Config: c.Satellite}).Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, st)
	}

	for _, f := range st.Files {
		c.Out.Printf("%s/%s  %d bytes\n", st.Folder, f.Name, f.Size)
	}

	if st.BlockedUntil != "" {
		c.Out.Printf("Garmin's service asked to wait until %s.\n", st.BlockedUntil)
	}

	c.Out.Println(st.Note)

	return nil
}

func (c *Command) satelliteUpdate(ctx context.Context, sess *watchsession.Session) error {
	up, err := (upkeep.SatelliteUpdateAction{Config: c.Satellite}).Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, up)
	}

	for _, f := range up.Files {
		state := "already current"
		if f.Changed {
			state = "written and read back"
		}

		c.Out.Printf("%s  %d bytes, %s, %s\n", f.Name, f.Bytes, f.Source, state)
	}

	c.Out.Println(up.Note)

	return nil
}

func (c *Command) notes(notes []string) {
	for _, n := range notes {
		c.Out.Println(n)
	}
}

func mib(b int64) string {
	return strconv.FormatFloat(float64(b)/(1<<20), 'f', 1, 64) + " MiB"
}
