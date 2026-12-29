// Package cli adapts watch operations to command-line syntax and output.
package cli

import (
	"context"
	"flag"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
)

// Commands uses supplied writers and already leased Sessions. Discovery is a
// separate no-watch operation; the adapter owns no device or process lifecycle.
type Commands struct {
	clix.Output

	Actions  watch.Actions
	Discover Discover
}

// Discover lists the devices the computer sees.
type Discover func(context.Context) ([]device.Info, error)

func (c *Commands) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)

	return fs
}
