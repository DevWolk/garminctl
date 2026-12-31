//go:build desktop

// garmin-desktop starts the local server and opens its native application window.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/desktop"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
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

	host := devicehost.New(*root, *deviceID)
	source := app.ServerSource(*root, *deviceID, policy)
	serve := func(ctx context.Context, listener net.Listener) error {
		return app.ServeListener(ctx, listener, host.Open, source, *root == "", version, policy)
	}

	err = desktop.Run(version, func() (*desktop.Backend, error) { return desktop.StartBackend(ctx, *addr, source, serve) })

	return errors.Join(err, host.Close())
}
