package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/devicehost"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

func (c *cli) serve(ctx context.Context, line *clix.Line) error {
	addr := line.String("addr", "127.0.0.1:8787", "`ADDRESS` to listen on")
	autoSync := line.Bool("autosync", true, "sync, check updates and notify when a watch connects")
	tools, readOnly := toolFlags(line)

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	policy, err := app.ParseToolPolicy(*tools, *readOnly)
	if err != nil {
		return refusal.Invalidf("%v", err)
	}

	watch := devicehost.New(c.root, c.devID)
	server := app.Server{
		Host: c.host, Open: watch.Open, Source: app.ServerSource(c.root, c.devID, policy),
		Version: c.buildVersion, AutoSync: *autoSync && c.root == "", Policy: policy,
	}

	err = server.Listen(ctx, *addr)

	return errors.Join(err, watch.Close())
}

func (c *cli) mcp(ctx context.Context, line *clix.Line) error {
	tools, readOnly := toolFlags(line)

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	policy, err := app.ParseToolPolicy(*tools, *readOnly)
	if err != nil {
		return refusal.Invalidf("%v", err)
	}

	watch := devicehost.New(c.root, c.devID)
	server := app.Server{
		Host: c.host, Open: watch.Open, Source: "", // only the page of a server asks for it
		Version: c.buildVersion, AutoSync: false, Policy: policy,
	}
	err = server.ServeMCP(ctx, &mcp.StdioTransport{})

	return errors.Join(err, watch.Close())
}

// toolFlags adds the MCP tool selection options to a line.
func toolFlags(line *clix.Line) (tools *string, readOnly *bool) {
	tools = line.String("tools", "", "MCP tool `PROFILES` to offer, comma-separated: "+strings.Join(app.ToolProfiles, ", ")+" (default all)")
	readOnly = line.Bool("read-only", false, "offer only MCP tools that change nothing; the HTTP API still writes")

	return tools, readOnly
}
