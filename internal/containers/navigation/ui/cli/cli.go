// Package cli offers GPX files, courses and saved locations on the command line.
package cli

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions navigation.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "gpx ls", Help: "GPX files waiting for the watch, courses and saved locations", Run: (*Commands).list},
		{Name: "gpx send", Args: "FILE", Help: "copy a GPX file to the watch; a watch may ignore it", Run: (*Commands).send},
		{Name: "gpx course", Args: "FILE", Help: "turn a GPX track or route into a course file on the watch", Run: (*Commands).course},
		{Name: "gpx places", Args: "FILE", Help: "turn a GPX file's waypoints into a saved-locations file on the watch", Run: (*Commands).places},
		{Name: "gpx rm", Args: "PATH SIZE", Help: "delete a file gpx ls listed, if its size still matches", Run: (*Commands).remove},
	}
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	lib, err := c.Manager.Use(ctx, c.Actions.List.Run)
	if err != nil {
		return err
	}

	return c.Print(lib, func() { c.printLibrary(lib) })
}

func (c *Commands) printLibrary(lib *navigation.Library) {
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
}

func (c *Commands) send(ctx context.Context, line *clix.Line) error {
	sent, err := deliver(ctx, c, line, c.Actions.SendGPX.Run)
	if err != nil {
		return err
	}

	return c.Print(sent, func() {
		c.Out.Printf("wrote %s: %d tracks, %d routes, %d waypoints, %d bytes. %s\n", sent.Path, sent.Tracks, sent.Routes, sent.Waypoints, sent.Bytes, sent.Note)
	})
}

func (c *Commands) course(ctx context.Context, line *clix.Line) error {
	sent, err := deliver(ctx, c, line, c.Actions.SendCourse.Run)
	if err != nil {
		return err
	}

	return c.Print(sent, func() {
		c.Out.Printf("wrote %s: course %q, %d points, %.1f km, %d course points. %s\n", sent.Path, sent.Name, sent.Points, float64(sent.DistanceM)/1000, sent.CoursePoints, sent.Note)

		if len(sent.LeftOut) > 0 {
			c.Out.Printf("left out, too far from the path: %s\n", strings.Join(sent.LeftOut, ", "))
		}
	})
}

func (c *Commands) places(ctx context.Context, line *clix.Line) error {
	sent, err := deliver(ctx, c, line, c.Actions.SendPlaces.Run)
	if err != nil {
		return err
	}

	return c.Print(sent, func() {
		c.Out.Printf("wrote %s: %d places. %s\n", sent.Path, len(sent.Places), sent.Note)

		if len(sent.Shortened) > 0 {
			c.Out.Printf("shortened, the watch takes 15 bytes of a name: %s\n", strings.Join(sent.Shortened, ", "))
		}
	})
}

// deliver reads the one GPX file the line names and hands it to an action.
func deliver[T any](ctx context.Context, c *Commands, line *clix.Line, run func(context.Context, *watchsession.Session, string, []byte) (T, error)) (T, error) {
	var none T

	words, err := line.Read(1, 1)
	if err != nil {
		return none, err
	}

	data, err := readGPX(words[0])
	if err != nil {
		return none, err
	}

	return c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (T, error) {
		return run(ctx, sess, filepath.Base(words[0]), data)
	})
}

// readGPX reads a GPX file, refusing a size the watch side refuses too.
func readGPX(file string) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}

	if info.Size() > navigation.MaxGPXBytes {
		return nil, refusal.Invalidf("%s is %d bytes; at most %d are accepted", file, info.Size(), navigation.MaxGPXBytes)
	}

	return os.ReadFile(file) //nolint:gosec // the user names the file to send
}

func (c *Commands) remove(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, 2)
	if err != nil {
		return err
	}

	size, err := strconv.ParseInt(words[1], 10, 64)
	if err != nil {
		return refusal.Invalidf("SIZE is the file size in bytes from gpx ls, got %q", words[1])
	}

	r, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*navigation.Removable, error) {
		return c.Actions.Remove.Run(ctx, sess, words[0], size)
	})
	if err != nil {
		return err
	}

	return c.Print(r, func() { c.Out.Printf("removed %s (%s)\n", r.Path, r.What) })
}
