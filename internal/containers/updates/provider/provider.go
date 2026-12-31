// Package provider registers the updates feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Feature builds the feature's actions once and hands them to its routes and tools.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (updates.Actions, error) {
		config := updates.Config{URL: updates.DefaultURL, Client: updates.HTTPClient}
		return updates.New(config, di.Need[updates.InstalledApps](r), di.Need[updates.InvalidateFor](r)), nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[updates.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[updates.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[updates.Actions](r)}, nil
	})
}
