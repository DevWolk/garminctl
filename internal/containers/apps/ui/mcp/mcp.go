// Package mcp adapts installed-app Actions to typed MCP tools.
package mcp

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools uses the backend's Manager and canonical current-epoch schema state.
type Tools struct {
	Manager     *watchsession.Manager
	CacheFor    func(*watchsession.Session) *apps.SchemaCache
	BindContext func(context.Context) (context.Context, context.CancelFunc)
}

type empty struct{}

type appsResult struct {
	Apps []apps.App `json:"apps"`
}

type appIn struct {
	App string `json:"app" jsonschema:"app name, file name or store ID from watch_apps"`
}

type appSchemaIn struct {
	App string `json:"app" jsonschema:"app name, file name or store ID from watch_apps"`
	Key string `json:"key,omitempty" jsonschema:"restrict to one setting key; omit for all"`
}

type appSetIn struct {
	App    string         `json:"app" jsonschema:"app name, file name or store ID from watch_apps"`
	Values map[string]any `json:"values" jsonschema:"keys to change with their new values; for dropdowns pass the option label (e.g. \"Body Battery %\") or its value, for toggles on/off, colors as RRGGBB hex strings where the schema says so"`
}

type hideIn struct {
	App    string `json:"app" jsonschema:"the entry's name, file id or store id from watch_apps; prefix the kind (glance:ID, app:ID, activity:NAME) when an app has several entries"`
	Hidden bool   `json:"hidden" jsonschema:"true removes it from the watch's activity list / glance loop / apps, false puts it back"`
}

type rmIn struct {
	App     string `json:"app" jsonschema:"the app's name, file id or store id from watch_apps"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"true removes the app; without it the tool only names the app it would remove"`
}

type installIn struct {
	Data string `json:"data" jsonschema:"the Connect IQ .prg file's bytes as standard base64, up to 32 MB"`
}

type installResult struct {
	Path string `json:"path"`
	Note string `json:"note"`
}

type hiddenResult struct {
	Hidden bool   `json:"hidden"`
	Backup string `json:"backup"`
	Note   string `json:"note"`
}

type removedResult struct {
	Removed     []string `json:"removed"`
	WouldRemove string   `json:"wouldRemove,omitempty"`
	FileName    string   `json:"fileName,omitempty"`
	Note        string   `json:"note"`
}

// RegisterTools adds the apps tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_apps",
		Description: "List installed apps, watch faces, glances and activities, including visibility. Use a Connect IQ app's fileName with the app settings tools.",
		Annotations: mcpx.ReadOnly("List watch apps", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (appsResult, error) {
		apps, err := (apps.ReadRegistryAction{}).Run(ctx, lease.Session())
		return appsResult{Apps: apps}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_app_settings",
		Description: "Read Connect IQ app or watch face settings, including labels and types when available. Use watch_app_settings_schema for options.",
		Annotations: mcpx.ReadOnly("Read app settings", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in appIn) (*apps.AppSettings, error) {
		return apps.NewReadSettingsAction(t.CacheFor(lease.Session())).Run(ctx, lease.Session(), in.App)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_app_settings_schema",
		Description: "Read an app's setting labels, options, ranges and read-only markers from the store. Pass key to return one setting.",
		Annotations: mcpx.ReadOnly("App settings schema", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in appSchemaIn) (*ciqstore.Schema, error) {
		sc, err := apps.NewSchemaAction(t.CacheFor(lease.Session())).Run(ctx, lease.Session(), in.App)
		if err != nil {
			return nil, err
		}

		if in.Key == "" {
			return sc, nil
		}

		st, ok := sc.Get(in.Key)
		if !ok {
			return nil, fmt.Errorf("no setting %q", in.Key)
		}

		return &ciqstore.Schema{Source: sc.Source, Settings: []ciqstore.Setting{*st}}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_set_app_settings",
		Description: "Save Connect IQ app or watch face settings directly to the watch. Validates against the store schema when available; option labels are accepted.",
		Annotations: mcpx.Writes("Change app settings", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in appSetIn) (*apps.AppSettings, error) {
		return apps.NewApplySettingsAction(t.CacheFor(lease.Session())).Run(ctx, lease.Session(), in.App, in.Values)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_set_app_hidden",
		Description: "Queue visibility changes for a built-in or Connect IQ activity, glance or app. Applies on unplug. Includes a registry backup path when available.",
		Annotations: mcpx.Writes("Hide or show app", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in hideIn) (hiddenResult, error) {
		backup, err := (apps.VisibilityAction{}).Run(ctx, lease.Session(), in.App, in.Hidden)
		if err != nil {
			return hiddenResult{}, err
		}

		return hiddenResult{Hidden: in.Hidden, Backup: backup, Note: "Applied when the USB session ends; ask the user to unplug the watch."}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_remove_app",
		Description: "Permanently delete an app, its settings and data. Without confirm it only names the app; with confirm=true it is removed. Unplug to finish removal. Built-in apps and the Connect IQ Store app are protected.",
		Annotations: mcpx.Writes("Remove app", true, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in rmIn) (removedResult, error) {
		action := apps.NewRemoveAction(t.CacheFor(lease.Session()))
		if !in.Confirm {
			app, err := action.Preview(ctx, lease.Session(), in.App)
			if err != nil {
				return removedResult{}, err
			}

			return removedResult{Removed: []string{}, WouldRemove: app.Name, FileName: app.FileName, Note: "Nothing was deleted. Ask the user, then call again with confirm=true."}, nil
		}

		removed, err := action.Run(ctx, lease.Session(), in.App)
		if err != nil {
			return removedResult{}, err
		}

		return removedResult{Removed: removed, Note: "The watch finishes the removal when the USB session ends; ask the user to unplug it."}, nil
	}))

	t.registerInstall(srv)
}

// registerInstall adds the tool that copies a .prg file to the watch.
func (t *Tools) registerInstall(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_install_app",
		Description: "Copy a Connect IQ .prg file, passed as base64, to the watch's app folder. The watch installs it when the USB session ends.",
		Annotations: mcpx.Writes("Install app", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in installIn) (installResult, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return installResult{}, err
		}

		p, err := apps.NewInstallPRGAction(t.CacheFor(lease.Session())).Run(ctx, lease.Session(), data)
		if err != nil {
			return installResult{}, err
		}

		return installResult{Path: p, Note: "The watch installs the app when the USB session ends; ask the user to unplug it."}, nil
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "apps" }
