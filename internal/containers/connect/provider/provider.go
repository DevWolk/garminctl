// Package provider registers the connect feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/connect/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
// Every Cloud it creates shares one account client and one configuration.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (connect.CloudFor, error) {
		account, config := do.MustInvoke[*gc.Client](i), do.MustInvoke[connect.Config](i)

		return func(sess *watchsession.Session) *connect.Cloud { return connect.NewCloud(sess, account, config) }, nil
	}),
	do.Lazy(func(i do.Injector) (connect.JobFor, error) {
		manager, account, config := do.MustInvoke[*watchsession.Manager](i), do.MustInvoke[*gc.Client](i), do.MustInvoke[connect.Config](i)

		return func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
			return connect.NewJobCloud(manager, epoch, account, config)
		}, nil
	}),
	do.Lazy(func(i do.Injector) (connect.Actions, error) {
		return connect.New(
			do.MustInvoke[*gc.Client](i),
			do.MustInvoke[connect.CloudFor](i),
			do.MustInvoke[connect.JobFor](i),
			do.MustInvoke[*connect.SyncCoordinator](i),
			do.MustInvoke[connect.ForgetCopies](i),
		), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Command, error) {
		return &cli.Command{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[connect.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[connect.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[connect.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
