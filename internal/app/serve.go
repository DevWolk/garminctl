package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpserver"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/DevWolk/garminctl/internal/ship/web"
)

// ToolProfiles names the MCP tool profiles, one per feature.
var ToolProfiles = []string{"activities", "apps", "connect", "health", "music", "navigation", "settings", "store", "updates", "upkeep", "watch", "workouts"}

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

// Server is one backend of garminctl over a watch.
type Server struct {
	web.Options
	Host container.Host
	Open watchsession.Opener
}

// Listen serves the page, the HTTP API and MCP on an address.
func (s Server) Listen(ctx context.Context, addr string) error {
	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}

	return s.Serve(ctx, listener)
}

// Serve is Listen on a port that is bound already. It closes the listener.
func (s Server) Serve(ctx context.Context, listener net.Listener) error {
	return s.serve(listener, NewRuntime(ctx, s.Open, s.Host))
}

func (s Server) serve(listener net.Listener, runtime *process.Runtime) error {
	features, err := webFeatures(runtime, s.Host)
	if err != nil {
		return errors.Join(err, listener.Close(), closeUnserved(runtime))
	}

	return web.ServeRuntime(listener, runtime, s.Options, features)
}

// ServeMCP offers the MCP tools alone over transport, for a client that started
// garminctl itself. Of the options it reads the version and the policy.
func (s Server) ServeMCP(ctx context.Context, transport mcp.Transport) error {
	return s.serveMCP(NewRuntime(ctx, s.Open, s.Host), transport)
}

func (s Server) serveMCP(runtime *process.Runtime, transport mcp.Transport) error {
	services, err := container.NewServer(runtime, s.Host)
	if err != nil {
		return errors.Join(err, closeUnserved(runtime))
	}

	tools, err := di.All[mcpx.ToolRegistrar](services)
	if err != nil {
		return errors.Join(err, closeUnserved(runtime))
	}

	return mcpserver.ServeRuntime(runtime, transport, s.Version, s.Policy, tools...)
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
// with its answer. version names the build, and releaseKey is what the signature
// of a newer one is checked with.
func NewCommandContainer(runtime *process.Runtime, host container.Host, output clix.Output, version, releaseKey string) (*di.Container, error) {
	return container.NewCommand(runtime, host, container.Command{
		Output: output,
		Build:  application.Build{Version: version, Key: releaseKey, OS: goruntime.GOOS, Arch: goruntime.GOARCH, File: os.Executable},
	})
}

// ThisComputer is the host of a program: the folders of the user who runs it and the
// network.
func ThisComputer() container.Host {
	return container.Host{
		Account:   func() *gc.Client { return gc.New(gc.DefaultStorePath()) },
		Cache:     paths.Cache(),
		Transport: named{http.DefaultTransport},
	}
}

// named says in the requests to services without a sign-in that garminctl sends them.
// Garmin Connect has to be asked as Garmin's own app.
type named struct{ http.RoundTripper }

// RoundTrip leaves the request of the caller as it is, as a transport has to.
func (n named) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", "garminctl")

	return n.RoundTripper.RoundTrip(req)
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
				dx, err := sess.DeviceXML(ctx)
				if err != nil {
					return "", err
				}

				return dx.Description, nil
			},
			SoftwareUpdates: softwareUpdateNames(di.Need[updates.Actions](r)),
			AutoSync:        di.Need[connect.Actions](r).AutoSync.Run,
		}, nil
	})
}

// softwareUpdateNames names the offered watch updates that are neither installed nor on
// the watch as "product version".
func softwareUpdateNames(actions updates.Actions) func(context.Context, watchsession.ConnectionEpoch) ([]string, error) {
	return func(ctx context.Context, epoch watchsession.ConnectionEpoch) ([]string, error) {
		offered, err := actions.CheckSoftware.Run(ctx, epoch)
		if err != nil {
			return nil, err
		}

		var names []string

		for _, u := range offered {
			if u.ToInstall() {
				names = append(names, u.ProductName+" "+u.Version)
			}
		}

		return names, nil
	}
}
