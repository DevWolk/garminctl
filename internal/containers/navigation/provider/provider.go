// Package provider registers the navigation feature in the dependency container.
package provider

import (
	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	"github.com/DevWolk/garminctl/internal/containers/navigation/ui/http"
	"github.com/DevWolk/garminctl/internal/containers/navigation/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Package builds the feature's actions once and hands them to its adapters.
var Package = do.Package(
	do.Lazy(func(do.Injector) (navigation.Actions, error) {
		return navigation.New(), nil
	}),
	do.Lazy(func(i do.Injector) (*cli.Command, error) {
		return &cli.Command{Output: do.MustInvoke[clix.Output](i), Actions: do.MustInvoke[navigation.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*http.Handler, error) {
		return &http.Handler{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[navigation.Actions](i)}, nil
	}),
	do.Lazy(func(i do.Injector) (*mcp.Tools, error) {
		return &mcp.Tools{Manager: do.MustInvoke[*watchsession.Manager](i), Actions: do.MustInvoke[navigation.Actions](i), BindContext: do.MustInvoke[mcpx.Binder](i)}, nil
	}),
)
