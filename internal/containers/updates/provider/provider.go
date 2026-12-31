// Package provider registers the updates feature in the dependency container.
package provider

import (
	nethttp "net/http"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Feature builds the feature's actions once and hands them to its routes and tools.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (updates.Actions, error) {
		return updates.New(di.Need[nethttp.RoundTripper](r), di.Need[*ciqstore.Client](r), di.Need[*watchsession.Manager](r), di.Need[updates.InstalledApps](r)), nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[updates.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Actions: di.Need[updates.Actions](r)}, nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[updates.Actions](r)}, nil
	})
}
