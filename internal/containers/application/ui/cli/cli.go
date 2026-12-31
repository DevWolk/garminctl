// Package cli offers the update of garminctl on the command line.
package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Actions application.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "self-update", Help: "replace this program with the newest release and keep the old one beside it (Linux only)", Run: (*Commands).update},
	}
}

func (c *Commands) update(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	update, err := c.Actions.Update.Run(ctx, func(version string) { c.ErrOut.Println("downloading", version) })
	if err != nil {
		return err
	}

	return c.Print(update, func() {
		if update.File == "" {
			c.Out.Printf("nothing to update: this is %s, the newest release is %s\n", update.Version, update.Newest)
			return
		}

		c.Out.Printf("updated %s from %s to %s\n", update.File, update.Version, update.Newest)
		c.Out.Println("the old program is", update.Previous)
		c.Out.Println("a server that is running keeps the old version until you restart it")
	})
}
