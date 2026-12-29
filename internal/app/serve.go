package app

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/httpx"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/mcpserver"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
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

	return serveListenerRuntime(listener, runtime, host(), source, autoSync, version, policy)
}

// ServeListener assembles the shared HTTP/MCP/watch backend. The web shell owns
// the listener and drains/closes the supplied runtime when serving ends. source
// names what open reads (see WatchSource) so a desktop window reuses only a
// server for the same watch or directory.
func ServeListener(ctx context.Context, listener net.Listener, open watchsession.Opener, source string, autoSync bool, version string) error {
	runtime := NewRuntime(ctx, open)
	return serveListenerRuntime(listener, runtime, host(), source, autoSync, version, mcpx.Policy{})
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

// NewCommandContainer registers the features for one command line, which ends
// with its answer. version and updateKey name the build for the application
// commands.
func NewCommandContainer(runtime *process.Runtime, output clix.Output, version, updateKey string) (*di.Container, error) {
	return container.NewCommand(runtime, host(), container.Command{
		Output:      output,
		Application: func() application.Ports { return ApplicationRecoveryPorts(version, updateKey) },
	})
}

// host is what every process shares: the saved account, its copies and the
// settings snapshots.
func host() container.Host {
	return container.Host{
		Account:      func() *gc.Client { return gc.New(gc.DefaultStorePath()) },
		Snapshots:    settings.DefaultSnapshotStore(),
		ForgetCopies: ForgetApplicationSessionCopies,
	}
}

func serveListenerRuntime(listener net.Listener, runtime *process.Runtime, host container.Host, source string, autoSync bool, version string, policy mcpx.Policy) error {
	features, err := webFeatures(runtime, host)
	if err != nil {
		return errors.Join(err, listener.Close(), closeUnserved(runtime))
	}

	features.MCPPolicy, features.Source = policy, source

	return web.ServeRuntime(listener, runtime, autoSync, version, features)
}

// closeUnserved ends a runtime that no shell took over.
func closeUnserved(runtime *process.Runtime) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(runtime.Context()), web.ShutdownTimeout)
	defer cancel()

	return runtime.Close(ctx)
}

// webFeatures builds the features of a web server.
func webFeatures(runtime *process.Runtime, host container.Host) (web.Features, error) {
	services, err := container.NewServer(runtime, host, webShell)
	if err != nil {
		return web.Features{}, err
	}

	features, err := di.Get[web.Features](services)
	if err != nil {
		return web.Features{}, err
	}

	features.HTTP, err = di.All[httpx.RouteRegistrar](services)
	if err != nil {
		return web.Features{}, err
	}

	features.MCP, err = di.All[mcpx.ToolRegistrar](services)

	return features, err
}

// webShell registers what the web shell itself asks of the features.
func webShell(r *di.Registry) {
	di.Provide(r, func(r *di.Resolver) (web.Features, error) {
		summary := di.Need[watch.Actions](r).Summary

		return web.Features{
			WatchSummary: func(ctx context.Context, sess *watchsession.Session) (any, error) {
				return summary.Run(ctx, sess)
			},
			WatchModel: func(ctx context.Context, sess *watchsession.Session) (string, error) {
				current, err := summary.Run(ctx, sess)
				if err != nil {
					return "", err
				}

				return current.Model, nil
			},
			SoftwareUpdates: softwareUpdateNames(di.Need[updates.Actions](r)),
			Refresh:         refreshWith(di.Need[apps.SchemaCacheFor](r)),
			AutoSync:        di.Need[connect.Actions](r).AutoSync.Run,
		}, nil
	})
}

// softwareUpdateNames names the offered watch updates as "product version".
func softwareUpdateNames(actions updates.Actions) func(context.Context, *watchsession.Session) ([]string, error) {
	return func(ctx context.Context, sess *watchsession.Session) ([]string, error) {
		offered, err := actions.CheckSoftware.Run(ctx, sess)
		if err != nil {
			return nil, err
		}

		names := make([]string, 0, len(offered))
		for _, u := range offered {
			names = append(names, u.ProductName+" "+u.Version)
		}

		return names, nil
	}
}

// refreshWith drops the leased Session's cached files and the app schemas
// cached for that connection.
func refreshWith(cacheFor apps.SchemaCacheFor) func(*watchsession.Session) {
	return func(sess *watchsession.Session) { cacheFor(sess).Reset(sess.Refresh()) }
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
	return serveMCPRuntime(NewRuntime(ctx, open), host(), version, transport, policy)
}

func serveMCPRuntime(runtime *process.Runtime, host container.Host, version string, transport mcp.Transport, policy mcpx.Policy) error {
	services, err := container.NewServer(runtime, host)
	if err != nil {
		return errors.Join(err, closeUnserved(runtime))
	}

	tools, err := di.All[mcpx.ToolRegistrar](services)
	if err != nil {
		return errors.Join(err, closeUnserved(runtime))
	}

	return mcpserver.ServeRuntime(runtime, transport, version, policy, tools...)
}
