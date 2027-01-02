package cli

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *Commands) devices(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	devs, err := c.Actions.ListDevices.Run(ctx)
	if err != nil {
		return err
	}

	return c.Print(devs, func() {
		if len(devs) == 0 {
			c.Out.Println("no devices found")
		}

		for _, d := range devs {
			c.Out.Printf("%s\t%s\t%s\n", d.Name, d.Manufacturer, d.ID)
		}
	})
}

func (c *Commands) info(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	sum, err := c.Manager.Use(ctx, c.Actions.Info.Run)
	if err != nil {
		return err
	}

	return c.Print(sum, func() {
		c.Out.Printf("Device:     %s (%s)\n", sum.Model, sum.Device.Name)
		c.Out.Printf("Part:       %s   Unit ID: %d\n", sum.PartNumber, sum.UnitID)
		c.Out.Printf("Software:   %s\n", sum.Software)
		c.Out.Printf("Apps:       %d installed entries\n", sum.AppCount)
		c.Out.Printf("NewFiles:   %d pending\n", sum.PendingNewFiles)

		for _, f := range sum.Pending {
			c.Out.Printf("  %s\n", pendingLine(f))

			for _, change := range f.Changes {
				c.Out.Printf("    %s\n", change)
			}
		}

		if sum.Storage != nil {
			c.Out.Printf("Storage:    %.2f GB free of %.2f GB\n", float64(sum.Storage.FreeBytes)/1e9, float64(sum.Storage.CapacityBytes)/1e9)
		}
	})
}

func pendingLine(f watch.PendingFile) string {
	line := f.What
	if f.From != "" {
		line += ", from " + f.From
	}

	return line + " (" + path.Base(f.Path) + ")"
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(0, 1)
	if err != nil {
		return err
	}

	entries, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]device.Entry, error) {
		return c.Actions.ListFiles.Run(ctx, sess, strings.Join(words, ""))
	})
	if err != nil {
		return err
	}

	return c.printEntries(entries)
}

// printEntries sorts what it prints; JSON keeps the order of the watch.
func (c *Commands) printEntries(entries []device.Entry) error {
	return c.Print(entries, func() {
		slices.SortFunc(entries, func(a, b device.Entry) int {
			if a.Dir == b.Dir {
				return strings.Compare(a.Name, b.Name)
			}

			if a.Dir {
				return -1
			}

			return 1
		})

		tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)

		for _, e := range entries {
			if e.Dir {
				fmt.Fprintf(tw, "%s/\t\t%s\n", e.Name, e.Modified)
			} else {
				fmt.Fprintf(tw, "%s\t%d\t%s\n", e.Name, e.Size, e.Modified)
			}
		}

		_ = tw.Flush() // Out keeps the error
	})
}

// cat prints text, describes binary data or saves it to a local file.
func (c *Commands) cat(ctx context.Context, line *clix.Line) error {
	out := line.String("o", "", "write to this `FILE`")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	data, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]byte, error) {
		return c.Actions.ReadFile.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	if *out != "" {
		return os.WriteFile(*out, data, 0o600)
	}

	if isText(data) {
		_, err = c.Out.Write(data)
		return err
	}

	c.Out.Printf("%d bytes (binary); use -o FILE to save\n", len(data))

	return nil
}

func isText(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}

	return true
}

func (c *Commands) put(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, 2)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(words[0])
	if err != nil {
		return err
	}

	_, err = c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, c.Actions.WriteFile.Run(ctx, sess, words[1], data)
	})
	if err != nil {
		return err
	}

	c.Out.Printf("wrote %d bytes to %s\n", len(data), words[1])

	return nil
}

func (c *Commands) remove(ctx context.Context, line *clix.Line) error {
	return c.change(ctx, line, c.Actions.DeleteFile.Run)
}

func (c *Commands) mkdir(ctx context.Context, line *clix.Line) error {
	return c.change(ctx, line, c.Actions.MakeDirectory.Run)
}

func (c *Commands) change(ctx context.Context, line *clix.Line, run func(context.Context, *watchsession.Session, string) error) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	_, err = c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, run(ctx, sess, words[0])
	})

	return err
}

// decode prints FIT records with their profile names.
func (c *Commands) decode(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	msgs, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]fit.NamedMessage, error) {
		return c.Actions.Decode.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(msgs, func() {
		for _, m := range msgs {
			c.printMessage(m)
		}
	})
}

func (c *Commands) printMessage(m fit.NamedMessage) {
	c.Out.Printf("%s[%d]:", cmp.Or(m.Name, fmt.Sprintf("mesg%d", m.Num)), m.Index)

	for _, f := range m.Fields {
		if f.Value != nil {
			c.Out.Printf(" %s=%v", cmp.Or(f.Name, fmt.Sprintf("f%d", f.Num)), f.Value)
		}
	}

	c.Out.Println()
}
