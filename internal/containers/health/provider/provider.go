// Package provider registers the health feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/health/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (health.Actions, error) {
		return health.New(
			do.MustInvoke[*fit.Profile](i),
			do.MustInvoke[*health.ActivityCoordinator](i),
			do.MustInvoke[health.AccessFor](i),
			do.MustInvoke[health.DecodeFirst](i),
		), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Command, error) {
		return &cli.Command{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[health.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[health.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[health.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
