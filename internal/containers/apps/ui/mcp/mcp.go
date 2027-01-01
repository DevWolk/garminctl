// Package mcp adapts installed-app Actions to typed MCP tools.
package mcp

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools has the actions of the feature.
type Tools struct {
	Actions apps.Actions
}

type empty struct{}

type appsResult struct {
	Apps         []apps.App           `json:"apps"`
	Pending      *apps.PendingChanges `json:"pending,omitempty" jsonschema:"changes that wait for the unplug; apps shows the lists as they are now"`
	PendingError string               `json:"pendingError,omitempty"`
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

type arrangeIn struct {
	Kind        string   `json:"kind" jsonschema:"the entries' typeName from watch_apps: activity, glance or app"`
	Order       []string `json:"order,omitempty" jsonschema:"entries to put first, in this order; the others keep their order after them. Name, file id or store id from watch_apps"`
	Before      string   `json:"before,omitempty" jsonschema:"entry to put them right before, instead of first"`
	Favourite   []string `json:"favourite,omitempty" jsonschema:"entries to mark as favourites"`
	Unfavourite []string `json:"unfavourite,omitempty" jsonschema:"entries to remove from the favourites"`
}

type queuedResult struct {
	Backup string `json:"backup"`
	Note   string `json:"note"`
}

const queuedNote = "Applied when the USB session ends; ask the user to unplug the watch. watch_apps lists what waits until then."

type cancelIn struct {
	Confirm bool `json:"confirm,omitempty" jsonschema:"true drops the changes; without it the tool only lists them"`
}

type cancelResult struct {
	Changes *apps.PendingChanges `json:"changes,omitempty"`
	Dropped bool                 `json:"dropped"`
	Note    string               `json:"note"`
}

type removeIn struct {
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

type removedResult struct {
	Removed     []string `json:"removed"`
	WouldRemove string   `json:"wouldRemove,omitempty"`
	FileName    string   `json:"fileName,omitempty"`
	Note        string   `json:"note"`
}

// RegisterTools adds the apps tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_apps",
		Description: "List installed apps, watch faces, glances and activities, with visibility and favourites, and the changes that wait for the unplug. Use a Connect IQ app's fileName with the app settings tools.",
		Annotations: mcpx.ReadOnly("List watch apps", false),
	}, func(ctx context.Context, sess *watchsession.Session, _ empty) (appsResult, error) {
		installed, err := t.Actions.Registry.Run(ctx, sess)
		if err != nil {
			return appsResult{}, err
		}

		pending, err := t.Actions.Pending.Run(ctx, sess)
		out := appsResult{Apps: installed, Pending: pending}

		if errors.Is(err, apps.ErrUnreadableQueue) {
			out.PendingError, err = err.Error(), nil
		}

		return out, err
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_app_settings",
		Description: "Read Connect IQ app or watch face settings, including labels and types when available. Use watch_app_settings_schema for options.",
		Annotations: mcpx.ReadOnly("Read app settings", true),
	}, func(ctx context.Context, sess *watchsession.Session, in appIn) (*apps.AppSettings, error) {
		return t.Actions.ReadSettings.Run(ctx, sess, in.App)
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_app_settings_schema",
		Description: "Read an app's setting labels, options, ranges and read-only markers from the store. Pass key to return one setting.",
		Annotations: mcpx.ReadOnly("App settings schema", true),
	}, func(ctx context.Context, sess *watchsession.Session, in appSchemaIn) (*ciqstore.Schema, error) {
		return t.Actions.Schema.Run(ctx, sess, in.App, in.Key)
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_set_app_settings",
		Description: "Save Connect IQ app or watch face settings directly to the watch. Validates against the store schema when available; option labels are accepted.",
		Annotations: mcpx.Writes("Change app settings", false, true),
	}, func(ctx context.Context, sess *watchsession.Session, in appSetIn) (*apps.AppSettings, error) {
		return t.Actions.ApplySettings.Run(ctx, sess, in.App, in.Values)
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_set_app_hidden",
		Description: "Queue visibility changes for a built-in or Connect IQ activity, glance or app. Applies on unplug. Includes a registry backup path when available.",
		Annotations: mcpx.Writes("Hide or show app", false, false),
	}, func(ctx context.Context, sess *watchsession.Session, in hideIn) (queuedResult, error) {
		backup, err := t.Actions.Visibility.Run(ctx, sess, in.App, in.Hidden)
		if err != nil {
			return queuedResult{}, err
		}

		return queuedResult{Backup: backup, Note: queuedNote}, nil
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_arrange_apps",
		Description: "Queue a new order and favourite marks for the entries of one kind (activity, glance or app). Calls add up with each other and with watch_set_app_hidden, and apply together on unplug. A watch may ignore or not show favourites; after the unplug watch_apps lists the ones it stored.",
		Annotations: mcpx.Writes("Arrange apps", false, false),
	}, func(ctx context.Context, sess *watchsession.Session, in arrangeIn) (queuedResult, error) {
		res, err := t.Actions.Arrange.Run(ctx, sess, apps.Arrangement{Kind: in.Kind, Order: in.Order, Before: in.Before, Favourite: in.Favourite, Unfavourite: in.Unfavourite})
		if err != nil {
			return queuedResult{}, err
		}

		return queuedResult{Backup: res.Backup, Note: queuedNote}, nil
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_cancel_app_changes",
		Description: "Drop the app changes that wait for the unplug: visibility, order and favourites. The watch keeps its lists as they are. Without confirm it only lists the changes.",
		Annotations: mcpx.Writes("Cancel app changes", true, false),
	}, func(ctx context.Context, sess *watchsession.Session, in cancelIn) (cancelResult, error) {
		pending, err := t.Actions.Pending.Run(ctx, sess)
		unreadable := errors.Is(err, apps.ErrUnreadableQueue)

		switch {
		case err != nil && !unreadable:
			return cancelResult{}, err
		case in.Confirm:
			return cancelResult{Changes: pending, Dropped: true, Note: "The watch keeps its app lists as they are."}, t.Actions.Cancel.Run(ctx, sess)
		case unreadable:
			return cancelResult{Note: err.Error() + ". Nothing was dropped. Ask the user, then call again with confirm=true."}, nil
		case len(pending.Entries)+len(pending.Order) == 0:
			return cancelResult{Changes: pending, Note: "No change of visibility, order or favourites is waiting."}, nil
		default:
			return cancelResult{Changes: pending, Note: "Nothing was dropped. Ask the user, then call again with confirm=true."}, nil
		}
	})

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_remove_app",
		Description: "Permanently delete an app, its settings and data. Without confirm it only names the app; with confirm=true it is removed. Unplug to finish removal. Built-in apps and the Connect IQ Store app are protected.",
		Annotations: mcpx.Writes("Remove app", true, false),
	}, func(ctx context.Context, sess *watchsession.Session, in removeIn) (removedResult, error) {
		if !in.Confirm {
			app, err := t.Actions.Remove.Preview(ctx, sess, in.App)
			if err != nil {
				return removedResult{}, err
			}

			return removedResult{Removed: []string{}, WouldRemove: app.Name, FileName: app.FileName, Note: mcpx.NothingDeleted}, nil
		}

		removed, err := t.Actions.Remove.Run(ctx, sess, in.App)
		if err != nil {
			return removedResult{}, err
		}

		return removedResult{Removed: removed, Note: "The watch finishes the removal when the USB session ends; ask the user to unplug it."}, nil
	})

	t.registerInstall(srv)
}

// registerInstall adds the tool that copies a .prg file to the watch.
func (t *Tools) registerInstall(srv *mcpx.Server) {
	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "watch_install_app",
		Description: "Copy a Connect IQ .prg file, passed as base64, to the watch's app folder. The watch installs it when the USB session ends.",
		Annotations: mcpx.Writes("Install app", false, false),
	}, func(ctx context.Context, sess *watchsession.Session, in installIn) (installResult, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return installResult{}, err
		}

		p, err := t.Actions.Install.Run(ctx, sess, data)
		if err != nil {
			return installResult{}, err
		}

		return installResult{Path: p, Note: "The watch installs the app when the USB session ends; ask the user to unplug it."}, nil
	})
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "apps" }
