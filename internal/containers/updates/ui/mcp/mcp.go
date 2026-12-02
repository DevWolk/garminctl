// Package mcp adapts watch update Actions to typed tools.
package mcp

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tools uses the runtime's existing watch and current feature cache callbacks.
type Tools struct {
	Manager       *watchsession.Manager
	Config        func() updates.Config
	Registry      func(*watchsession.Session) updates.InstalledApps
	InvalidateFor func(*watchsession.Session) func(uint64)
	BindContext   func(context.Context) (context.Context, context.CancelFunc)
}
type (
	empty     struct{}
	installIn struct {
		PartNumber string `json:"partNumber" jsonschema:"part number returned by watch_check_updates"`
	}
	removeIn struct {
		PartNumber string `json:"partNumber" jsonschema:"part number of an update watch_check_updates marks onWatch"`
		Confirm    bool   `json:"confirm,omitempty" jsonschema:"true deletes the file; without it the tool only names it"`
	}
	removeResult struct {
		Removed     string `json:"removed,omitempty"`
		WouldRemove string `json:"wouldRemove,omitempty"`
		Bytes       int64  `json:"bytes"`
		Note        string `json:"note,omitempty"`
	}
)

type updatesResult struct {
	Software      []updates.SoftwareUpdate `json:"software"`
	Apps          []updates.AppUpdate      `json:"apps"`
	SoftwareError string                   `json:"softwareError,omitempty"`
	AppsError     string                   `json:"appsError,omitempty"`
}

type softwareResult struct {
	Parts []updates.SoftwarePart `json:"parts"`
}

// RegisterTools adds the update tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_check_updates",
		Description: "Check for watch software and Connect IQ app updates. Installs nothing. Use a software result's partNumber with watch_install_update.",
		Annotations: mcpx.ReadOnly("Check for updates", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (updatesResult, error) {
		sw, swErr := updates.NewCheckSoftwareAction(t.Config()).Run(ctx, lease.Session())
		apps, appErr := updates.NewCheckAppsAction(t.Registry(lease.Session())).Run(ctx)

		out := updatesResult{Software: sw, Apps: apps}
		if swErr != nil {
			out.SoftwareError = swErr.Error()
		}

		if appErr != nil {
			out.AppsError = appErr.Error()
		}

		return out, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_install_update",
		Description: "Download and verify one software update, then write it to the watch. Unplug to install. Primary firmware restarts the watch; ask the user before installing it.",
		Annotations: mcpx.Writes("Install update", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in installIn) (*updates.InstallResult, error) {
		return updates.NewInstallSoftwareAction(t.Config(), t.InvalidateFor(lease.Session())).Run(ctx, lease.Session(), in.PartNumber)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_remove_update_file",
		Description: "Delete an offered update's file that is still on the watch (watch_check_updates marks it onWatch). Use it only when the watch was unplugged since the file was copied and did not install it; before an unplug the file is waiting to install. Files in the main Garmin folder, Garmin/SID and Garmin/GPS are never deleted. Without confirm it only names the file.",
		Annotations: mcpx.Writes("Remove update file", true, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in removeIn) (removeResult, error) {
		action := updates.RemoveUpdateFileAction{Config: t.Config()}
		if !in.Confirm {
			r, err := action.Preview(ctx, lease.Session(), in.PartNumber)
			if err != nil {
				return removeResult{}, err
			}

			return removeResult{WouldRemove: r.Path, Bytes: r.Bytes, Note: "Nothing was deleted. Ask the user whether the watch was unplugged since the file was copied, then call again with confirm=true."}, nil
		}

		r, err := action.Run(ctx, lease.Session(), in.PartNumber)
		if err != nil {
			return removeResult{}, err
		}

		return removeResult{Removed: r.Path, Bytes: r.Bytes}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_software",
		Description: "List the software parts installed on the watch, with part numbers and versions, from GARMIN/Device.fit. Checks nothing online.",
		Annotations: mcpx.ReadOnly("Installed software", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (softwareResult, error) {
		parts, err := (updates.InventoryAction{}).Run(ctx, lease.Session())
		if parts == nil {
			parts = []updates.SoftwarePart{}
		}

		return softwareResult{Parts: parts}, err
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "updates" }
