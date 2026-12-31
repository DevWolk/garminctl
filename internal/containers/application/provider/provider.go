// Package provider registers the application feature in the dependency container
// of the command line. The native window builds the same actions itself, once it
// knows its backend.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/application/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
)

// Feature builds the feature's actions once.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (application.Actions, error) {
		return application.New(di.Need[application.Ports](r)), nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Actions: di.Need[application.Actions](r)}, nil
	})
}
