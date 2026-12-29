package container

import (
	"github.com/samber/do/v2"

	appshttp "github.com/DevWolk/garminctl/internal/containers/apps/ui/http"
	appsmcp "github.com/DevWolk/garminctl/internal/containers/apps/ui/mcp"
	connecthttp "github.com/DevWolk/garminctl/internal/containers/connect/ui/http"
	connectmcp "github.com/DevWolk/garminctl/internal/containers/connect/ui/mcp"
	healthhttp "github.com/DevWolk/garminctl/internal/containers/health/ui/http"
	healthmcp "github.com/DevWolk/garminctl/internal/containers/health/ui/mcp"
	musichttp "github.com/DevWolk/garminctl/internal/containers/music/ui/http"
	musicmcp "github.com/DevWolk/garminctl/internal/containers/music/ui/mcp"
	navigationhttp "github.com/DevWolk/garminctl/internal/containers/navigation/ui/http"
	navigationmcp "github.com/DevWolk/garminctl/internal/containers/navigation/ui/mcp"
	settingshttp "github.com/DevWolk/garminctl/internal/containers/settings/ui/http"
	settingsmcp "github.com/DevWolk/garminctl/internal/containers/settings/ui/mcp"
	storehttp "github.com/DevWolk/garminctl/internal/containers/store/ui/http"
	storemcp "github.com/DevWolk/garminctl/internal/containers/store/ui/mcp"
	updateshttp "github.com/DevWolk/garminctl/internal/containers/updates/ui/http"
	updatesmcp "github.com/DevWolk/garminctl/internal/containers/updates/ui/mcp"
	upkeephttp "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/http"
	upkeepmcp "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/mcp"
	watchhttp "github.com/DevWolk/garminctl/internal/containers/watch/ui/http"
	watchmcp "github.com/DevWolk/garminctl/internal/containers/watch/ui/mcp"
	workoutshttp "github.com/DevWolk/garminctl/internal/containers/workouts/ui/http"
	workoutsmcp "github.com/DevWolk/garminctl/internal/containers/workouts/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

// Adapters returns the HTTP and the MCP adapter of every feature.
func Adapters(i do.Injector) (routes []httpx.RouteRegistrar, tools []mcpx.ToolRegistrar) {
	add := func(route httpx.RouteRegistrar, tool mcpx.ToolRegistrar) {
		routes, tools = append(routes, route), append(tools, tool)
	}

	add(do.MustInvoke[*settingshttp.Handler](i), do.MustInvoke[*settingsmcp.Tools](i))
	add(do.MustInvoke[*watchhttp.Handler](i), do.MustInvoke[*watchmcp.Tools](i))
	add(do.MustInvoke[*appshttp.Handler](i), do.MustInvoke[*appsmcp.Tools](i))
	add(do.MustInvoke[*storehttp.Handler](i), do.MustInvoke[*storemcp.Tools](i))
	add(do.MustInvoke[*updateshttp.Handler](i), do.MustInvoke[*updatesmcp.Tools](i))
	add(do.MustInvoke[*upkeephttp.Handler](i), do.MustInvoke[*upkeepmcp.Tools](i))
	add(do.MustInvoke[*musichttp.Handler](i), do.MustInvoke[*musicmcp.Tools](i))
	add(do.MustInvoke[*navigationhttp.Handler](i), do.MustInvoke[*navigationmcp.Tools](i))
	add(do.MustInvoke[*workoutshttp.Handler](i), do.MustInvoke[*workoutsmcp.Tools](i))
	add(do.MustInvoke[*healthhttp.Handler](i), do.MustInvoke[*healthmcp.Tools](i))
	add(do.MustInvoke[*connecthttp.Handler](i), do.MustInvoke[*connectmcp.Tools](i))

	return routes, tools
}
