// Package provider registers the apps feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/apps/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/apps/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/apps/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (apps.Actions, error) {
		return apps.New(do.MustInvoke[apps.SchemaCacheFor](i)), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Commands, error) {
		return &cli.Commands{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[apps.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[apps.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[apps.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
