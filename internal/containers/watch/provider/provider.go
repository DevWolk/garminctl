// Package provider registers the watch feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Feature builds the feature's actions once and hands them to its routes and tools.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (watch.Actions, error) {
		return watch.New(di.Need[*watchsession.Manager](r), di.Need[*fit.Profile](r), di.Need[watch.AppCount](r), di.Need[watch.BackupRoot](r), di.Need[watch.Discover](r)), nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[watch.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[watch.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[watch.Actions](r)}, nil
	})
}
