// Package cli adapts watch operations to command-line syntax and output.
package cli

import (
	"flag"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// Commands uses supplied writers and already leased Sessions. Devices needs no
// watch; the adapter owns no device or process lifecycle.
type Commands struct {
	clix.Output

	Actions watch.Actions
}

func (c *Commands) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.ErrOut)

	return fs
}
