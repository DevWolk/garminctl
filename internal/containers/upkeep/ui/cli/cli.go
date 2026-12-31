// Package cli offers the upkeep of the watch on the command line.
package cli

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions upkeep.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "upkeep crashes", Help: "the watch's error log and the files in Garmin/Debug", Run: (*Commands).crashes},
		{Name: "upkeep storage", Help: "space by kind of file, capacity and memory dumps", Run: (*Commands).storage},
		{Name: "upkeep free-space", Args: "[-dry-run]", Help: "copy old memory dumps to the computer, then remove them", Run: (*Commands).freeSpace},
		{Name: "upkeep satellite", Help: "satellite data the watch holds", Run: (*Commands).satellite},
		{Name: "upkeep satellite update", Help: "download fresh satellite data", Run: (*Commands).satelliteUpdate},
	}
}

func (c *Commands) crashes(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	r, err := c.Manager.Use(ctx, c.Actions.Crashes.Run)
	if err != nil {
		return err
	}

	return c.Print(r, func() {
		if len(r.Crashes) == 0 {
			c.Out.Println("The error log is empty.")
		}

		for _, x := range r.Crashes {
			c.Out.Printf("%-20s %-24s software %-8s x%d\n", cmp.Or(x.Time, "time unknown"), x.Cause, x.SoftwareVersion, x.Count)
		}

		for _, f := range r.Files {
			c.Out.Printf("file  %-48s %10d  %s\n", f.Path, f.Size, f.Kind)
		}

		c.notes(r.Notes)
	})
}

func (c *Commands) storage(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	st, err := c.Manager.Use(ctx, c.Actions.Storage.Run)
	if err != nil {
		return err
	}

	return c.Print(st, func() {
		if st.CapacityBytes > 0 {
			c.Out.Printf("capacity %s, free %s\n", mib(int64(st.CapacityBytes)), mib(int64(st.FreeBytes))) //nolint:gosec // watch capacities are far below 2^63
		}

		for _, k := range st.Kinds {
			c.Out.Printf("%-11s %10s  %d files\n", k.Kind, mib(k.Bytes), k.Files)
		}

		c.printDumps(st.Dumps, st.RemovableBytes)
		c.notes(st.Notes)
	})
}

func (c *Commands) freeSpace(ctx context.Context, line *clix.Line) error {
	dryRun := line.Bool("dry-run", false, "only list the memory dumps")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	if *dryRun {
		return c.dumps(ctx)
	}

	freed, err := c.Manager.Use(ctx, c.Actions.FreeSpace.Run)
	if freed == nil {
		return err
	}

	return errors.Join(c.Print(freed, func() { c.printFreed(freed) }), err) // some may be gone before the error
}

func (c *Commands) dumps(ctx context.Context) error {
	d, err := c.Manager.Use(ctx, c.Actions.FreeSpace.Preview)
	if err != nil {
		return err
	}

	return c.Print(d, func() {
		c.printDumps(d.Dumps, d.RemovableBytes)
		c.notes(d.Notes)
	})
}

func (c *Commands) printDumps(dumps []upkeep.Dump, removable int64) {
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

func (c *Commands) printFreed(freed *upkeep.Freed) {
	for _, d := range freed.Removed {
		c.Out.Printf("removed %s (%s)\n", d.Path, mib(d.Size))
	}

	if freed.CopiedTo != "" {
		c.Out.Printf("copies in %s; freed %s\n", freed.CopiedTo, mib(freed.FreedBytes))
	} else {
		c.Out.Println("Nothing to remove.")
	}

	c.notes(freed.Notes)
}

func (c *Commands) satellite(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	st, err := c.Manager.Use(ctx, c.Actions.SatelliteStatus.Run)
	if err != nil {
		return err
	}

	return c.Print(st, func() {
		for _, f := range st.Files {
			age := ""
			if f.Created != "" {
				age = "  from " + f.Created
			}

			if f.Outdated {
				age += ", out of date"
			}

			c.Out.Printf("%s/%s  %d bytes%s\n", st.Folder, f.Name, f.Size, age)
		}

		if st.BlockedUntil != "" {
			c.Out.Printf("Garmin's service asked to wait until %s.\n", st.BlockedUntil)
		}

		c.Out.Println(st.Note)
	})
}

func (c *Commands) satelliteUpdate(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	up, err := c.Manager.Use(ctx, c.Actions.SatelliteUpdate.Run)
	if err != nil {
		return err
	}

	return c.Print(up, func() {
		for _, f := range up.Files {
			state := "already current"
			if f.Changed {
				state = "written and read back"
			}

			c.Out.Printf("%s  %d bytes, %s, %s\n", f.Name, f.Bytes, f.Source, state)
		}

		c.Out.Println(up.Note)
	})
}

func (c *Commands) notes(notes []string) {
	for _, n := range notes {
		c.Out.Println(n)
	}
}

func mib(b int64) string {
	return strconv.FormatFloat(float64(b)/(1<<20), 'f', 1, 64) + " MiB"
}
