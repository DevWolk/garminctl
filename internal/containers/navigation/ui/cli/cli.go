// Package cli adapts navigation Actions to the gpx command.
package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Command receives output writers from the entry point.
type Command struct {
	Out     *clix.Printer
	JSON    bool
	Actions navigation.Actions
}

const usage = "usage: gpx ls | gpx send FILE | gpx rm PATH SIZE"

// Run handles gpx ls, send and rm within an already held Session.
func (c *Command) Run(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}

	switch {
	case args[0] == "ls" && len(args) == 1:
		return c.list(ctx, sess)
	case args[0] == "send" && len(args) == 2:
		return c.send(ctx, sess, args[1])
	case args[0] == "rm" && len(args) == 3:
		size, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return clix.UsageErrorf("SIZE is the file size in bytes from gpx ls")
		}

		return c.remove(ctx, sess, args[1], size)
	}

	return clix.UsageErrorf(usage)
}

func (c *Command) list(ctx context.Context, sess *watchsession.Session) error {
	lib, err := c.Actions.List.Run(ctx, sess)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, lib)
	}

	if lib.GPXInput == "" {
		c.Out.Println("This watch takes no GPX files over USB.")
	}

	for _, f := range lib.Waiting {
		c.Out.Printf("waiting   %-40s %8d  GPX still waiting; a watch may ignore it\n", f.Path, f.Size)
	}

	for _, r := range lib.Courses {
		c.Out.Printf("course    %-40s %8d  %s (%s)\n", r.Path, r.Size, r.Name, r.Origin)
	}

	for _, l := range lib.Locations {
		c.Out.Printf("locations %-40s %8d  %d saved (%s)\n", l.Path, l.Size, len(l.Names), l.Origin)

		for _, n := range l.Names {
			c.Out.Printf("          %s\n", n)
		}
	}

	if len(lib.Waiting)+len(lib.Courses)+len(lib.Locations) == 0 {
		c.Out.Println("No GPX files, courses or saved locations.")
	}

	return nil
}

func (c *Command) send(ctx context.Context, sess *watchsession.Session, file string) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}

	if info.Size() > navigation.MaxGPXBytes {
		return fmt.Errorf("%s is %d bytes; at most %d are accepted", file, info.Size(), navigation.MaxGPXBytes)
	}

	data, err := os.ReadFile(file) //nolint:gosec // the user names the file to send
	if err != nil {
		return err
	}

	sent, err := c.Actions.SendGPX.Run(ctx, sess, filepath.Base(file), data)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, sent)
	}

	c.Out.Printf("wrote %s: %d tracks, %d routes, %d waypoints, %d bytes. %s\n", sent.Path, sent.Tracks, sent.Routes, sent.Waypoints, sent.Bytes, sent.Note)

	return nil
}

func (c *Command) remove(ctx context.Context, sess *watchsession.Session, p string, size int64) error {
	r, err := c.Actions.Remove.Run(ctx, sess, p, size)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, r)
	}

	c.Out.Printf("removed %s (%s)\n", r.Path, r.What)

	return nil
}
