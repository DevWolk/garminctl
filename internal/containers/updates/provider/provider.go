// Package provider registers the updates feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/updates/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
var Package = do.Package(
	do.Lazy(func(i do.Injector) (updates.Actions, error) {
		config := updates.Config{URL: updates.DefaultURL, Client: updates.HTTPClient}
		return updates.New(config, do.MustInvoke[updates.InstalledApps](i), do.MustInvoke[updates.InvalidateFor](i)), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Command, error) {
		return &cli.Command{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[updates.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[updates.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[updates.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
