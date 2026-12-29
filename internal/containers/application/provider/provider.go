// Package provider registers the application feature in the dependency container
// of the command line. The native window builds the same actions itself, once it
// knows its backend.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/application/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// Package builds the feature's actions once and hands them to its adapter.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (application.Actions, error) {
		return application.New(do.MustInvoke[application.Ports](i)), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Command, error) {
		return &cli.Command{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[application.Actions](i)}, nil
	}),
)
