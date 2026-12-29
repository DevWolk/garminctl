// Package provider registers the health feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Module builds the feature's actions once and hands them to its adapters.
func Module(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (health.Actions, error) {
		return health.New(
			di.Need[*fit.Profile](r),
			di.Need[*health.ActivityCoordinator](r),
			di.Need[health.AccessFor](r),
			di.Need[health.DecodeFirst](r),
			di.Need[health.ExportDir](r),
		), nil
	})
	di.Provide(r, func(r *di.Resolver) (*cli.Command, error) {
		return &cli.Command{Output: di.Need[clix.Output](r), Actions: di.Need[health.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[health.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[health.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}
