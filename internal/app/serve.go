package app

import (
	"context"
	"net"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/samber/do/v2"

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

// host is what every process shares: the saved account and its copies.
func host() container.Host {
	return container.Host{
		Account:      func() *gc.Client { return gc.New(gc.DefaultStorePath()) },
		ForgetCopies: ForgetApplicationSessionCopies,
	}
}

func newServerContainer(runtime *process.Runtime) do.Injector { return container.New(runtime, host()) }

// NewCommandContainer builds the features of one command line, which ends with
// its answer. version and updateKey name the build for the application commands.
func NewCommandContainer(runtime *process.Runtime, output clix.Output, version, updateKey string) do.Injector {
	host := host()
	host.Output, host.DecodeFirst = output, true
	host.Application = func() application.Ports { return ApplicationRecoveryPorts(version, updateKey) }

	return container.New(runtime, host)
}

func serveListenerRuntime(listener net.Listener, runtime *process.Runtime, source string, autoSync bool, version string, policy mcpx.Policy) error {
	services := newServerContainer(runtime)
	routes, tools := container.Adapters(services)
	summary := do.MustInvoke[watch.Actions](services).Summary

	return web.ServeRuntime(listener, runtime, autoSync, version, web.Features{
		HTTP:      routes,
		MCP:       tools,
		MCPPolicy: policy,
		Source:    source,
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
		SoftwareUpdates: softwareUpdateNames(do.MustInvoke[updates.Actions](services)),
		Refresh:         refreshWith(do.MustInvoke[apps.SchemaCacheFor](services)),
		AutoSync:        do.MustInvoke[connect.Actions](services).AutoSync.Run,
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
	runtime := NewRuntime(ctx, open)
	_, tools := container.Adapters(newServerContainer(runtime))

	return mcpserver.ServeRuntime(runtime, transport, version, policy, tools...)
}
