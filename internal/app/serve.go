package app

import (
	"context"
	"net"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/apps"
	appshttp "github.com/DevWolk/garminctl/internal/containers/apps/ui/http"
	appsmcp "github.com/DevWolk/garminctl/internal/containers/apps/ui/mcp"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	connecthttp "github.com/DevWolk/garminctl/internal/containers/connect/ui/http"
	connectmcp "github.com/DevWolk/garminctl/internal/containers/connect/ui/mcp"
	healthhttp "github.com/DevWolk/garminctl/internal/containers/health/ui/http"
	healthmcp "github.com/DevWolk/garminctl/internal/containers/health/ui/mcp"
	musichttp "github.com/DevWolk/garminctl/internal/containers/music/ui/http"
	musicmcp "github.com/DevWolk/garminctl/internal/containers/music/ui/mcp"
	"github.com/DevWolk/garminctl/internal/containers/navigation"
	navigationhttp "github.com/DevWolk/garminctl/internal/containers/navigation/ui/http"
	navigationmcp "github.com/DevWolk/garminctl/internal/containers/navigation/ui/mcp"
	"github.com/DevWolk/garminctl/internal/containers/settings"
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
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	workoutshttp "github.com/DevWolk/garminctl/internal/containers/workouts/ui/http"
	workoutsmcp "github.com/DevWolk/garminctl/internal/containers/workouts/ui/mcp"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpserver"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/DevWolk/garminctl/internal/ship/web"
)

// ToolProfiles names the MCP tool profiles, one per feature.
var ToolProfiles = []string{"apps", "connect", "health", "music", "navigation", "settings", "store", "updates", "upkeep", "watch", "workouts"}

// ParseToolPolicy reads the -tools and -read-only options.
func ParseToolPolicy(tools string, readOnly bool) (mcpx.Policy, error) {
	return mcpx.ParsePolicy(tools, readOnly, ToolProfiles)
}

// ServerSource is WatchSource plus a restricting MCP policy, so a desktop
// window reuses only a server that offers the same tools.
func ServerSource(root, deviceID string, policy mcpx.Policy) string {
	source := WatchSource(root, deviceID)
	if p := policy.String(); p != "" {
		source = strings.TrimSpace(source + " " + p)
	}

	return source
}

// Serve binds an HTTP listener before constructing its backend owners.
func Serve(ctx context.Context, addr string, open watchsession.Opener, source string, autoSync bool, version string, policy mcpx.Policy) error {
	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}

	runtime := NewRuntime(ctx, open)

	return serveListenerRuntime(listener, runtime, source, autoSync, version, policy)
}

// ServeListener assembles the shared HTTP/MCP/watch backend. The web shell owns
// the listener and drains/closes the supplied runtime when serving ends. source
// names what open reads (see WatchSource) so a desktop window reuses only a
// server for the same watch or directory.
func ServeListener(ctx context.Context, listener net.Listener, open watchsession.Opener, source string, autoSync bool, version string) error {
	runtime := NewRuntime(ctx, open)
	return serveListenerRuntime(listener, runtime, source, autoSync, version, mcpx.Policy{})
}

// WatchSource names the data a server reads: "" for the first USB watch,
// "root:DIR" for a directory and "device:ID" for a chosen watch.
func WatchSource(root, deviceID string) string {
	switch {
	case root != "":
		if abs, err := filepath.Abs(root); err == nil {
			root = abs
		}

		return "root:" + filepath.Clean(root)
	case deviceID != "":
		return "device:" + deviceID
	default:
		return ""
	}
}

func serveListenerRuntime(listener net.Listener, runtime *process.Runtime, source string, autoSync bool, version string, policy mcpx.Policy) error {
	account := gc.New(gc.DefaultStorePath())
	ready := newReadyActions(runtime, account)

	return web.ServeRuntime(listener, runtime, autoSync, version, web.Features{
		HTTP: []httpx.RouteRegistrar{
			&connecthttp.Handler{Manager: runtime.Manager(), Client: account, Coordinator: runtime.Sync, CloudFor: ConnectFor(runtime, account), ForgetSessionCopies: ForgetApplicationSessionCopies, JobFor: func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
				return JobConnect(runtime, account, epoch)
			}},
			&healthhttp.Handler{Manager: runtime.Manager(), Profile: fit.MustProfile(), Activities: runtime.Activities, AccessFor: HealthAccess(runtime, account)},
			&workoutshttp.Handler{Manager: runtime.Manager(), Actions: ready.workouts},
			&musichttp.Handler{Manager: runtime.Manager()},
			&navigationhttp.Handler{Manager: runtime.Manager(), Actions: ready.navigation},
			&settingshttp.Handler{Manager: runtime.Manager(), Profile: fit.MustProfile(), Snapshots: settings.DefaultSnapshotStore()},
			&watchhttp.Handler{Manager: runtime.Manager(), Profile: fit.MustProfile()},
			&appshttp.Handler{Manager: runtime.Manager(), Actions: ready.apps},
			&storehttp.Handler{Manager: runtime.Manager(), Registry: StoreRegistry},
			&updateshttp.Handler{Manager: runtime.Manager(), Config: WatchUpdateConfig, Registry: UpdatesRegistry, InvalidateFor: updateInvalidator(runtime)},
			&upkeephttp.Handler{Manager: runtime.Manager(), Satellite: SatelliteConfig, CacheDir: paths.Cache},
		},
		MCP:             mcpTools(runtime, account, ready),
		MCPPolicy:       policy,
		Source:          source,
		WatchSummary:    WatchSummary,
		WatchModel:      WatchModel,
		SoftwareUpdates: SoftwareUpdateNames,
		Refresh:         refreshWith(runtime.AppSchemaCacheFor),
		AutoSync:        autoSyncNotes(account.LoggedIn, runtime.Sync, connectRunner(runtime, account)),
	})
}

// ServeMCP assembles a standalone stdio backend, with its own process owners.
func ServeMCP(ctx context.Context, open watchsession.Opener, version string, policy mcpx.Policy) error {
	return serveMCPTransport(ctx, open, version, &mcp.StdioTransport{}, policy)
}

// ServeMCPTransport assembles the same standalone backend over the caller's
// transport under the policy. It builds its own process owners and account
// client.
func ServeMCPTransport(ctx context.Context, open watchsession.Opener, version string, transport mcp.Transport, policy mcpx.Policy) error {
	return serveMCPTransport(ctx, open, version, transport, policy)
}

func serveMCPTransport(ctx context.Context, open watchsession.Opener, version string, transport mcp.Transport, policy mcpx.Policy) error {
	runtime := NewRuntime(ctx, open)
	account := gc.New(gc.DefaultStorePath())

	return mcpserver.ServeRuntime(runtime, transport, version, policy, mcpTools(runtime, account, newReadyActions(runtime, account))...)
}

// readyActions are the actions of the features that build them once for all
// their adapters.
type readyActions struct {
	apps       apps.Actions
	navigation navigation.Actions
	workouts   workouts.Actions
}

func newReadyActions(runtime *process.Runtime, account *gc.Client) readyActions {
	return readyActions{apps: apps.New(runtime.AppSchemaCacheFor), navigation: navigation.New(), workouts: WorkoutActions(runtime, account)}
}

func mcpTools(runtime *process.Runtime, account *gc.Client, ready readyActions) []mcpx.ToolRegistrar {
	return []mcpx.ToolRegistrar{settingsTools(runtime), watchTools(runtime), appsTools(runtime, ready.apps), storeTools(runtime), updatesTools(runtime), upkeepTools(runtime), musicTools(runtime), navigationTools(runtime, ready.navigation), workoutsTools(runtime, ready.workouts), healthTools(runtime, account), connectTools(runtime, account)}
}

func settingsTools(runtime *process.Runtime) *settingsmcp.Tools {
	return &settingsmcp.Tools{Manager: runtime.Manager(), Profile: fit.MustProfile(), Snapshots: settings.DefaultSnapshotStore(), BindContext: runtime.RequestContext}
}

func watchTools(runtime *process.Runtime) *watchmcp.Tools {
	return &watchmcp.Tools{Manager: runtime.Manager(), Profile: fit.MustProfile(), AppCount: WatchAppCount, BindContext: runtime.RequestContext}
}

func appsTools(runtime *process.Runtime, actions apps.Actions) *appsmcp.Tools {
	return &appsmcp.Tools{Manager: runtime.Manager(), Actions: actions, BindContext: runtime.RequestContext}
}

func storeTools(runtime *process.Runtime) *storemcp.Tools {
	return &storemcp.Tools{Manager: runtime.Manager(), Registry: StoreRegistry, BindContext: runtime.RequestContext}
}

func updatesTools(runtime *process.Runtime) *updatesmcp.Tools {
	return &updatesmcp.Tools{
		Manager:       runtime.Manager(),
		Config:        WatchUpdateConfig,
		Registry:      UpdatesRegistry,
		InvalidateFor: updateInvalidator(runtime),
		BindContext:   runtime.RequestContext,
	}
}

func upkeepTools(runtime *process.Runtime) *upkeepmcp.Tools {
	return &upkeepmcp.Tools{Manager: runtime.Manager(), BindContext: runtime.RequestContext, Satellite: SatelliteConfig, CacheDir: paths.Cache}
}

func musicTools(runtime *process.Runtime) *musicmcp.Tools {
	return &musicmcp.Tools{Manager: runtime.Manager(), BindContext: runtime.RequestContext}
}

func navigationTools(runtime *process.Runtime, actions navigation.Actions) *navigationmcp.Tools {
	return &navigationmcp.Tools{Manager: runtime.Manager(), Actions: actions, BindContext: runtime.RequestContext}
}

func workoutsTools(runtime *process.Runtime, actions workouts.Actions) *workoutsmcp.Tools {
	return &workoutsmcp.Tools{Manager: runtime.Manager(), Actions: actions, BindContext: runtime.RequestContext}
}

func healthTools(runtime *process.Runtime, account *gc.Client) *healthmcp.Tools {
	return &healthmcp.Tools{Manager: runtime.Manager(), Profile: fit.MustProfile(), Activities: runtime.Activities, AccessFor: HealthAccess(runtime, account), BindContext: runtime.RequestContext}
}

func connectTools(runtime *process.Runtime, account *gc.Client) *connectmcp.Tools {
	return &connectmcp.Tools{Manager: runtime.Manager(), Coordinator: runtime.Sync, CloudFor: ConnectFor(runtime, account), JobFor: func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
		return JobConnect(runtime, account, epoch)
	}, BindContext: runtime.RequestContext}
}
