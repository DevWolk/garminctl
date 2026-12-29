// Package provider registers the settings feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/containers/settings/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/settings/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/settings/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Module builds the feature's actions once and hands them to its adapters.
func Module(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (settings.Actions, error) {
		return settings.New(di.Need[*fit.Profile](r), di.Need[*settings.SnapshotStore](r)), nil
	})
	di.Provide(r, func(r *di.Resolver) (*cli.Command, error) {
		return &cli.Command{Output: di.Need[clix.Output](r), Actions: di.Need[settings.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[settings.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[settings.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}
