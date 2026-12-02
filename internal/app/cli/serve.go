package cli

import (
	"context"
	"flag"
	"strings"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
)

func (c *cli) serve(ctx context.Context, args []string) error {
	fs := c.flagSet("serve")
	addr := fs.String("addr", "127.0.0.1:8787", "listen address")
	autoSync := fs.Bool("autosync", true, "sync, check updates and notify when a watch connects")
	tools, readOnly := toolFlags(fs)

	if err := clix.ParseFlags(fs, args); err != nil {
		return err
	}

	policy, err := app.ParseToolPolicy(*tools, *readOnly)
	if err != nil {
		return clix.UsageErrorf("%v", err)
	}

	return app.Serve(ctx, *addr, c.opener(), app.ServerSource(c.root, c.devID, policy), *autoSync && c.root == "", c.buildVersion, policy)
}

func (c *cli) mcp(ctx context.Context, args []string) error {
	fs := c.flagSet("mcp")
	tools, readOnly := toolFlags(fs)

	if err := clix.ParseFlags(fs, args); err != nil {
		return err
	}

	policy, err := app.ParseToolPolicy(*tools, *readOnly)
	if err != nil {
		return clix.UsageErrorf("%v", err)
	}

	return app.ServeMCP(ctx, c.opener(), c.buildVersion, policy)
}

// toolFlags adds the MCP tool selection options to a flag set.
func toolFlags(fs *flag.FlagSet) (tools *string, readOnly *bool) {
	tools = fs.String("tools", "", "MCP tool profiles to offer, comma-separated: "+strings.Join(app.ToolProfiles, ", ")+" (default all)")
	readOnly = fs.Bool("read-only", false, "offer only MCP tools that change nothing; the HTTP API still writes")

	return tools, readOnly
}

func (c *cli) opener() func(ctx context.Context) (device.Device, error) {
	return func(ctx context.Context) (device.Device, error) {
		return openDevice(ctx, c.root, c.devID)
	}
}
