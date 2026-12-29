// Package mcp adapts settings Actions to typed MCP tools.
package mcp

import (
	"context"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools registers settings tools using the backend's existing watch owner.
// BindContext supplies the backend lifetime as well as caller cancellation.
type Tools struct {
	Manager     *watchsession.Manager
	Actions     settings.Actions
	BindContext mcpx.Binder
}

type settingsIn struct {
	IncludeUnknown bool   `json:"includeUnknown,omitempty" jsonschema:"also return undocumented fields without a name or a value"`
	Message        string `json:"message,omitempty" jsonschema:"restrict to one message, e.g. deviceSettings or userProfile"`
	Find           string `json:"find,omitempty" jsonschema:"return only rows whose message, field, value, its meaning, units, note or option names contain this text, ignoring case; all fields are searched"`
}

type screensIn struct {
	Find string `json:"find,omitempty" jsonschema:"return only activities whose name, sport or file contains this text, ignoring case"`
}

type diffIn struct {
	From string `json:"from,omitempty" jsonschema:"snapshot id to compare from; default the newest snapshot"`
	To   string `json:"to,omitempty" jsonschema:"snapshot id to compare to, or watch; default watch, the watch now"`
}

type snapshotResult struct {
	Snapshot *settings.Snapshot `json:"snapshot"`
	Saved    []string           `json:"saved" jsonschema:"ids of all saved snapshots, newest first"`
}

type schemaIn struct {
	Message string `json:"message" jsonschema:"message name or number, e.g. deviceSettings, userProfile, hrZone, zonesTarget"`
}

type setIn struct {
	Changes []settings.Change `json:"changes" jsonschema:"field changes: mesg and field (name or number), value (enum name, number or scaled value), optional index for repeated messages and arrayIndex for array fields"`
	DryRun  bool              `json:"dryRun,omitempty" jsonschema:"check the changes and return them with previous values without writing anything"`
}

type settingsResult struct {
	Rows []settings.Row `json:"rows"`
}

type screensResult struct {
	Profiles []settings.ActivityProfile `json:"profiles"`
}

type fieldsResult struct {
	Fields []settings.SchemaField `json:"fields"`
}

// RegisterTools preserves the three settings tools and their schema metadata.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_settings",
		Description: "Read watch settings with values, types, options and notes; meaning names the value of an undocumented field. Use watch_app_settings for Connect IQ apps and cloud_settings for Garmin Connect's copy.",
		Annotations: mcpx.ReadOnly("Read watch settings", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in settingsIn) (settingsResult, error) {
		rows, err := t.Actions.Read.Run(ctx, lease.Session(), in.Find)
		if err != nil {
			return settingsResult{}, err
		}

		return settingsResult{Rows: filterRows(rows, in)}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_data_screens",
		Description: "List the activity profiles of the watch with the data screens of each: the fields every page shows, in the watch's order, and whether the page is on. Read only; screens are changed on the watch or in Garmin Connect.",
		Annotations: mcpx.ReadOnly("Data screens", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in screensIn) (screensResult, error) {
		profiles, err := t.Actions.Screens.Run(ctx, lease.Session(), in.Find)
		return screensResult{Profiles: profiles}, err
	}))
	srv.Narrow("watch_settings", "Pass message (e.g. deviceSettings) or find to read fewer rows.")
	srv.Narrow("watch_data_screens", "Pass find with the name of an activity.")
	srv.Narrow("watch_settings_diff", "Compare two snapshots taken closer together.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_settings_schema",
		Description: "List documented settings fields, types, units and options. Use before watch_set_settings.",
		Annotations: mcpx.ReadOnly("Settings field schema", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(_ context.Context, _ *watchsession.Lease, in schemaIn) (fieldsResult, error) {
		fields, err := t.Actions.Schema.Run(in.Message)
		return fieldsResult{Fields: fields}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_set_settings",
		Description: "Queue watch settings changes and return their previous values; alreadySet marks values the watch already has. With dryRun nothing is written. Tell the user to unplug the watch to apply queued changes.",
		Annotations: mcpx.Writes("Change watch settings", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in setIn) (*settings.ApplyResult, error) {
		if in.DryRun {
			return t.Actions.Apply.Preview(ctx, lease.Session(), in.Changes)
		}

		return t.Actions.Apply.Run(ctx, lease.Session(), in.Changes)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_settings_snapshot",
		Description: "Save the watch's settings files (Settings.fit, activity profiles, app list, app settings) on the computer, to compare later with watch_settings_diff.",
		Annotations: mcpx.ReadOnly("Save a settings snapshot", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ struct{}) (snapshotResult, error) {
		snap, err := t.Actions.Snapshot.Run(ctx, lease.Session())
		if err != nil {
			return snapshotResult{}, err
		}

		saved, err := t.Actions.ListSnapshots.Run()
		res := snapshotResult{Snapshot: snap, Saved: make([]string, 0, len(saved))}

		for _, s := range saved {
			res.Saved = append(res.Saved, s.ID)
		}

		return res, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_settings_diff",
		Description: "Compare two settings snapshots, or a snapshot with the watch now: changed files and every added, removed or changed FIT value, keyed by message, index and field numbers.",
		Annotations: mcpx.ReadOnly("Compare settings snapshots", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in diffIn) (*settings.SnapshotDiff, error) {
		return t.Actions.Diff.Run(ctx, lease.Session(), in.From, in.To)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_settings_verify",
		Description: "After the watch was unplugged and connected again, check whether it took the settings changes queued by watch_set_settings.",
		Annotations: mcpx.ReadOnly("Check applied settings", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ struct{}) (*settings.VerifyResult, error) {
		return t.Actions.Verify.Run(ctx, lease.Session())
	}))
}

func filterRows(rows []settings.Row, in settingsIn) []settings.Row {
	out := make([]settings.Row, 0, len(rows))

	for _, r := range rows {
		if in.Find == "" && !in.IncludeUnknown && r.Hidden {
			continue
		}

		if in.Message != "" && r.Mesg != in.Message && strconv.FormatUint(uint64(r.MesgNum), 10) != in.Message {
			continue
		}

		out = append(out, r)
	}

	return out
}

// RegisterPrompts adds the guided settings change.
func (t *Tools) RegisterPrompts(srv *mcpx.Server) {
	srv.AddPrompt(&mcp.Prompt{
		Name:        "change_watch_setting",
		Title:       "Change a watch setting safely",
		Description: "Find a setting, preview the change, apply it and check it after the watch is unplugged.",
		Arguments:   []*mcp.PromptArgument{{Name: "request", Description: "what to change, in the user's words", Required: true}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		text := "Change a watch setting: " + req.Params.Arguments["request"] + `

1. Call watch_settings with find to locate the field; note its message, field and options.
2. Call watch_settings_snapshot so the change can be compared later.
3. Call watch_set_settings with dryRun=true and show the user the planned values; a change marked alreadySet needs nothing.
4. After the user agrees, call watch_set_settings without dryRun.
5. Ask the user to unplug the watch and plug it back in, then call watch_settings_verify and report each change's status.
If a field is managedByConnect, change it with cloud_set_settings instead, or Garmin Connect will restore its value.`

		return &mcp.GetPromptResult{
			Description: "Change a watch setting safely",
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
		}, nil
	}, "watch_settings", "watch_settings_snapshot", "watch_set_settings", "watch_settings_verify")
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "settings" }
