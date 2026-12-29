// Package cli adapts navigation Actions to the gpx command.
package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Command receives output writers from the entry point.
type Command struct {
	clix.Output

	Actions navigation.Actions
}

const usage = "usage: gpx ls | gpx send FILE | gpx course FILE | gpx places FILE | gpx rm PATH SIZE"

// Run handles gpx ls, send, course and rm within an already held Session.
func (c *Command) Run(ctx context.Context, sess *watchsession.Session, args []string) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}

	switch {
	case args[0] == "ls" && len(args) == 1:
		return c.list(ctx, sess)
	case args[0] == "send" && len(args) == 2:
		return c.send(ctx, sess, args[1])
	case args[0] == "course" && len(args) == 2:
		return c.course(ctx, sess, args[1])
	case args[0] == "places" && len(args) == 2:
		return c.places(ctx, sess, args[1])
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

	if lib.Warning != "" {
		c.Out.Println("⚠ " + lib.Warning)
	}

	for _, f := range lib.Waiting {
		c.Out.Printf("waiting   %-40s %8d  GPX still waiting; a watch may ignore it\n", f.Path, f.Size)
	}

	for _, r := range lib.Courses {
		c.Out.Printf("course    %-40s %8d  %s (%s)\n", r.Path, r.Size, r.Name, r.Origin)
	}

	for _, l := range lib.Locations {
		state := "saved (" + l.Origin + ")"
		if l.Waiting {
			state = "still waiting; a watch may ignore them"
		}

		c.Out.Printf("locations %-40s %8d  %d %s\n", l.Path, l.Size, len(l.Names), state)

		for _, n := range l.Names {
			c.Out.Printf("          %s\n", n)
		}
	}

	if len(lib.Waiting)+len(lib.Courses)+len(lib.Locations) == 0 {
		c.Out.Println("No GPX files, courses or saved locations.")
	}

	return nil
}

// readGPX reads a GPX file, refusing a size the watch side refuses too.
func readGPX(file string) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}

	if info.Size() > navigation.MaxGPXBytes {
		return nil, fmt.Errorf("%s is %d bytes; at most %d are accepted", file, info.Size(), navigation.MaxGPXBytes)
	}

	return os.ReadFile(file) //nolint:gosec // the user names the file to send
}

func (c *Command) course(ctx context.Context, sess *watchsession.Session, file string) error {
	data, err := readGPX(file)
	if err != nil {
		return err
	}

	sent, err := c.Actions.SendCourse.Run(ctx, sess, filepath.Base(file), data)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, sent)
	}

	c.Out.Printf("wrote %s: course %q, %d points, %.1f km, %d course points. %s\n", sent.Path, sent.Name, sent.Points, float64(sent.DistanceM)/1000, sent.CoursePoints, sent.Note)

	if len(sent.LeftOut) > 0 {
		c.Out.Printf("left out, too far from the path: %s\n", strings.Join(sent.LeftOut, ", "))
	}

	return nil
}

func (c *Command) places(ctx context.Context, sess *watchsession.Session, file string) error {
	data, err := readGPX(file)
	if err != nil {
		return err
	}

	sent, err := c.Actions.SendPlaces.Run(ctx, sess, filepath.Base(file), data)
	if err != nil {
		return err
	}

	if c.JSON {
		return clix.PrintJSON(c.Out, sent)
	}

	c.Out.Printf("wrote %s: %d places. %s\n", sent.Path, len(sent.Places), sent.Note)

	if len(sent.Shortened) > 0 {
		c.Out.Printf("shortened, the watch takes 15 bytes of a name: %s\n", strings.Join(sent.Shortened, ", "))
	}

	return nil
}

func (c *Command) send(ctx context.Context, sess *watchsession.Session, file string) error {
	data, err := readGPX(file)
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
