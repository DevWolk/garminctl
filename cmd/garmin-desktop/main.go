//go:build desktop

// garmin-desktop starts the local server and opens its native application window.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/desktop"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var version = "dev"

// updatePublicKey is compiled into both binaries; requests cannot set it.
var updatePublicKey string

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	startup, err := app.ApplicationStartupNotice(version)
	if err != nil {
		return err
	}

	err = openWindow(startup)
	if err != nil {
		startup.Trouble(err)
	}

	return err
}

func openWindow(startup *updatetransport.StartupNotice) error {
	addr := flag.String("addr", "127.0.0.1:8787", "local server address")
	root := flag.String("root", "", "watch directory for offline testing")
	deviceID := flag.String("device", "", "device ID (default: first Garmin device)")
	tools := flag.String("tools", "", "MCP tool profiles to offer, comma-separated: "+strings.Join(app.ToolProfiles, ", ")+" (default all)")
	readOnly := flag.Bool("read-only", false, "offer only MCP tools that change nothing; the HTTP API still writes")

	flag.Parse()

	policy, err := app.ParseToolPolicy(*tools, *readOnly)
	if err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	open := func(ctx context.Context) (device.Device, error) {
		return devicehost.Open(ctx, *root, *deviceID)
	}

	backend := &app.ApplicationBackend{MCPPolicy: policy}
	source := app.ServerSource(*root, *deviceID, policy)
	serve := func(ctx context.Context, listener net.Listener) error {
		return backend.ServeListener(ctx, listener, open, source, *root == "", version)
	}

	return desktop.Run(func() (*desktop.Backend, error) { return desktop.StartBackend(ctx, *addr, source, serve) }, desktop.Startup{AlreadyOpenExit: startup.AlreadyOpenExit(), Failed: startup.Failed, Trouble: startup.Trouble, Ready: func(ctx context.Context, scope desktop.Scope) {
		address, owned, err := scope.Backend()
		if err == nil {
			err = startup.Ready(ctx, address, owned)
		}

		if err != nil {
			slog.Error("application startup report failed", "error", err)
			startup.Trouble(err)
		}
	}}, func(scope desktop.Scope) []application.Service {
		return []application.Service{app.NewApplicationNativeService(version, updatePublicKey, scope, backend, os.Args[1:]...)}
	})
}
