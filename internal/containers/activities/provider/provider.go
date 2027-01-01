// Package provider registers the activities feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/activities/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/activities/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/activities/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Feature builds the feature's actions once and hands them to its routes and tools.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (activities.Actions, error) {
		return activities.New(di.Need[*fit.Profile](r), di.Need[*watchsession.Manager](r), di.Need[*activities.ActivityCoordinator](r), activities.Ports{
			Account:     di.Need[activities.OpenAccount](r),
			RestingHR:   di.Need[activities.RestingHR](r),
			DecodeFirst: di.Need[activities.DecodeFirst](r),
			Exports:     di.Need[activities.ExportDir](r),
		}), nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[activities.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Actions: di.Need[activities.Actions](r)}, nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[activities.Actions](r)}, nil
	})
}
