package cli

import (
	"context"
	"errors"
	"flag"
	"strings"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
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

	host := devicehost.New(c.root, c.devID)
	err = app.Serve(ctx, *addr, host.Open, app.ServerSource(c.root, c.devID, policy), *autoSync && c.root == "", c.buildVersion, policy)

	return errors.Join(err, host.Close())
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

	host := devicehost.New(c.root, c.devID)
	err = app.ServeMCP(ctx, host.Open, c.buildVersion, policy)

	return errors.Join(err, host.Close())
}

// toolFlags adds the MCP tool selection options to a flag set.
func toolFlags(fs *flag.FlagSet) (tools *string, readOnly *bool) {
	tools = fs.String("tools", "", "MCP tool profiles to offer, comma-separated: "+strings.Join(app.ToolProfiles, ", ")+" (default all)")
	readOnly = fs.Bool("read-only", false, "offer only MCP tools that change nothing; the HTTP API still writes")

	return tools, readOnly
}
