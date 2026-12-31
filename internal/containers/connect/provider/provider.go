// Package provider registers the connect feature in the dependency container.
package provider

import (
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Feature builds the feature's actions once and hands them to its routes and tools.
// Every Cloud it creates shares one account client and one configuration.
func Feature(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (connect.CloudFor, error) {
		account, config := di.Need[connect.OpenAccount](r), di.Need[connect.Config](r)

		return func(sess *watchsession.Session) *connect.Cloud { return connect.NewCloud(sess, account(), config) }, nil
	})
	di.Provide(r, func(r *di.Resolver) (connect.JobFor, error) {
		manager, account, config := di.Need[*watchsession.Manager](r), di.Need[connect.OpenAccount](r), di.Need[connect.Config](r)

		return func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
			return connect.NewJobCloud(manager, epoch, account(), config)
		}, nil
	})
	di.Provide(r, func(r *di.Resolver) (connect.Actions, error) {
		return connect.New(
			di.Need[connect.OpenAccount](r),
			di.Need[*watchsession.Manager](r),
			di.Need[connect.CloudFor](r),
			di.Need[connect.JobFor](r),
			di.Need[*connect.SyncCoordinator](r),
		), nil
	})
	di.Contribute(r, func(r *di.Resolver) (httpx.RouteRegistrar, error) {
		return &http.Handler{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[connect.Actions](r)}, nil
	})
	di.Contribute(r, func(r *di.Resolver) (mcpx.ToolRegistrar, error) {
		return &mcp.Tools{Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[connect.Actions](r), BindContext: di.Need[mcpx.Binder](r)}, nil
	})
}

// CLI adds the commands of the feature to a command line.
func CLI(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (*cli.Commands, error) {
		return &cli.Commands{Output: di.Need[clix.Output](r), Manager: di.Need[*watchsession.Manager](r), Actions: di.Need[connect.Actions](r)}, nil
	})
}
