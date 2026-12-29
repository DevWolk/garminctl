// Package provider registers the workouts feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/containers/workouts/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/workouts/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/workouts/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Module builds the feature's actions once and hands them to its adapters.
func Module(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (workouts.Actions, error) {
		return workouts.New(di.Need[workouts.Account](r), di.Need[workouts.DeliveryFor](r)), nil
	})
	di.Provide(r, func(r *di.Resolver) (*cli.Command, error) {
		return &cli.Command{Output: di.Need[clix.Output](r), Actions: di.Need[workouts.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[workouts.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[workouts.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}
