package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type (
	exportIn struct {
		File   string `json:"file" jsonschema:"activity file name from activities_list"`
		Format string `json:"format,omitempty" jsonschema:"gpx (default; needs GPS positions), tcx or csv"`
	}
	exportResult struct {
		Path   string `json:"path" jsonschema:"the file written on this computer"`
		Format string `json:"format"`
		Points int    `json:"points" jsonschema:"track points written"`
		Bytes  int    `json:"bytes"`
	}
)

// registerExport adds activity_export.
func (t *Tools) registerExport(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_export",
		Description: "Write every record of one activity to a file on this computer as GPX 1.1, TCX or CSV, and return its path. Files go to the garminctl/exports folder of the cache; an existing file is never replaced.",
		Annotations: mcpx.ReadOnly("Export activity", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in exportIn) (exportResult, error) {
		saved, err := t.Actions.SaveExport.Run(ctx, lease.Session(), in.File, in.Format)
		if err != nil {
			return exportResult{}, err
		}

		return exportResult{Path: saved.Path, Format: saved.Format, Points: saved.Points, Bytes: saved.Bytes}, nil
	}))
}
