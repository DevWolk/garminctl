// Package provider registers the watch feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/watch/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (watch.Actions, error) {
		return watch.New(do.MustInvoke[*fit.Profile](i), do.MustInvoke[watch.AppCount](i), do.MustInvoke[watch.BackupRoot](i)), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Commands, error) {
		return &cli.Commands{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[watch.Actions](i), Discover: do.MustInvoke[cli.Discover](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[watch.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[watch.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
