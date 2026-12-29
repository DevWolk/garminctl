// Package mcp adapts upkeep Actions to typed MCP tools.
package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools uses the runtime's shared Manager and lifecycle context binding.
type (
	Tools struct {
		Manager     *watchsession.Manager
		Actions     upkeep.Actions
		BindContext mcpx.Binder
	}
	empty  struct{}
	freeIn struct {
		Confirm bool `json:"confirm,omitempty" jsonschema:"true copies the removable memory dumps to the computer and deletes them from the watch; without it the tool only lists them"`
	}
	freeResult struct {
		WouldRemove []upkeep.Dump `json:"wouldRemove,omitempty"`
		Bytes       int64         `json:"bytes"`
		Freed       *upkeep.Freed `json:"freed,omitempty"`
		Notes       []string      `json:"notes,omitempty"`
	}
)

// RegisterTools adds the upkeep tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_crash_reports",
		Description: "Read the watch's error log (crashes, asserts, abnormal power-downs) with time, cause and software version; repeats within a minute are counted once. Also lists the files in Garmin/Debug. Unit IDs and backtraces are left out.",
		Annotations: mcpx.ReadOnly("Crash reports", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*upkeep.CrashReport, error) {
		return t.Actions.Crashes.Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_storage",
		Description: "Show the watch's space by kind (activities, apps, music, courses, maps, updates, logs, system) from the folders its GarminDevice.xml declares, plus capacity, free space and memory dumps that watch_free_space can remove.",
		Annotations: mcpx.ReadOnly("Storage by kind", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*upkeep.Storage, error) {
		return t.Actions.Storage.Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_free_space",
		Description: "Remove old memory dumps the watch wrote after crashes. The newest dump is always kept, and nothing is offered when the watch's file times are unreliable. Without confirm it lists what would go; with confirm=true each dump is copied to garminctl's cache directory, then deleted from the watch.",
		Annotations: mcpx.Writes("Free space", true, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in freeIn) (freeResult, error) {
		if !in.Confirm {
			d, err := t.Actions.FreeSpace.Preview(ctx, lease.Session())
			if err != nil {
				return freeResult{}, err
			}

			out := freeResult{WouldRemove: []upkeep.Dump{}, Bytes: d.RemovableBytes, Notes: d.Notes}
			for _, x := range d.Dumps {
				if x.Removable {
					out.WouldRemove = append(out.WouldRemove, x)
				}
			}

			out.Notes = append(out.Notes, "Nothing was deleted. Ask the user, then call again with confirm=true.")

			return out, nil
		}

		freed, err := t.Actions.FreeSpace.Run(ctx, lease.Session())
		if freed == nil {
			return freeResult{}, err
		}

		return freeResult{Bytes: freed.FreedBytes, Freed: freed}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "satellite_data",
		Description: "Show which satellite prediction (ephemeris) file the watch holds in GARMIN/RemoteSW, hidden files included, when a GPE file was made and whether it is out of date, and whether satellite_data_update can refresh it without the phone.",
		Annotations: mcpx.ReadOnly("Satellite data", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*upkeep.Satellite, error) {
		return t.Actions.SatelliteStatus.Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "satellite_data_update",
		Description: "Download fresh satellite prediction data from Garmin (no account, nothing about the watch is sent) and write it over the file the watch already uses, then read it back. The watch reads it after unplug. Honours the server's cache time and rate limit.",
		Annotations: mcpx.Writes("Update satellite data", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*upkeep.SatelliteUpdate, error) {
		return t.Actions.SatelliteUpdate.Run(ctx, lease.Session())
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "upkeep" }
