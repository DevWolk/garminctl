// Package mcp adapts Connect Actions to typed MCP tools.
package mcp

import (
	"context"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tools borrows the same account, coordinator and Manager as HTTP/auto.
type Tools struct {
	Manager     *watchsession.Manager
	Coordinator *connect.SyncCoordinator
	CloudFor    func(*watchsession.Session) *connect.Cloud
	JobFor      func(watchsession.ConnectionEpoch) *connect.Cloud
	BindContext func(context.Context) (context.Context, context.CancelFunc)
}
type empty struct{}

type syncIn struct {
	Upload   *bool `json:"upload,omitempty" jsonschema:"upload new activities and health files (default true)"`
	Download *bool `json:"download,omitempty" jsonschema:"pull what Garmin Connect queued for the watch (default true)"`
}

type cloudSettingsResult struct {
	Settings []connect.CloudSetting `json:"settings"`
}

type cloudSetIn struct {
	Changes map[string]any `json:"changes" jsonschema:"keys from cloud_settings with their new values, e.g. {\"timeFormat\":\"time_twenty_four_hr\",\"mountingSide\":\"LEFT\"}"`
}

type messagesResult struct {
	Messages []message `json:"messages"`
}

// message is a queued item without the account's device id.
type message struct {
	ID       int64  `json:"messageId"`
	Type     string `json:"messageType"`
	Status   string `json:"messageStatus"`
	Name     string `json:"name,omitempty"`
	FileType string `json:"fileType,omitempty"`
}

type syncStatusResult struct {
	Running   bool                `json:"running"`
	StartedAt string              `json:"startedAt,omitempty"`
	EndedAt   string              `json:"endedAt,omitempty"`
	Log       []string            `json:"log"`
	Result    *connect.SyncResult `json:"result,omitempty"`
	Error     string              `json:"error,omitempty"`
}

// RegisterTools adds the Garmin Connect tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_status",
		Description: "Read Garmin Connect sign-in and account status, plus watch registration when connected. Works without a watch.",
		Annotations: mcpx.ReadOnly("Garmin Connect status", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, *connect.CloudStatus, error) {
		ctx, cancel := t.BindContext(ctx)
		defer cancel()

		lease, err := t.Manager.Acquire(ctx)
		if err != nil {
			release, admissionErr := t.Manager.Gate().Enter(ctx)
			if admissionErr != nil {
				return nil, nil, admissionErr
			}
			defer release()

			return nil, (connect.StatusAction{Cloud: t.CloudFor(nil)}).Run(ctx), nil
		}

		out := (connect.StatusAction{Cloud: t.CloudFor(lease.Session())}).Run(lease.Context())

		return nil, out, lease.Release()
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_sync",
		Description: "Upload recorded files to Garmin Connect, then download queued apps, settings, workouts and courses to the watch. Recognizes duplicate uploads.",
		Annotations: mcpx.Writes("Sync with Garmin Connect", false, true),
	}, t.syncTool())

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_settings",
		Description: "Read watch settings saved in Garmin Connect. Use cloud_set_settings to keep Connect's values consistent with local changes.",
		Annotations: mcpx.ReadOnly("Garmin Connect settings", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (cloudSettingsResult, error) {
		items, err := (connect.SettingsAction{Cloud: t.CloudFor(lease.Session())}).Run(ctx)
		return cloudSettingsResult{Settings: items}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_set_settings",
		Description: "Save Garmin Connect settings and fetch any settings file it queues. Unplug to apply downloaded changes. Use for fields marked managedByConnect.",
		Annotations: mcpx.Writes("Change Connect settings", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in cloudSetIn) (*connect.CloudApplyResult, error) {
		return (connect.ApplySettingsAction{Cloud: t.CloudFor(lease.Session())}).Run(ctx, in.Changes)
	}))

	t.registerQueue(srv)
}

// registerQueue adds the tools that show what is waiting and what the last
// sync did.
func (t *Tools) registerQueue(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_messages",
		Description: "List what Garmin Connect has queued for the watch: workouts, courses, settings and apps that cloud_sync downloads. Delivers nothing.",
		Annotations: mcpx.ReadOnly("Queued for the watch", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (messagesResult, error) {
		msgs, err := (connect.MessagesAction{Cloud: t.CloudFor(lease.Session())}).Run(ctx)
		if err != nil {
			return messagesResult{}, err
		}

		out := messagesResult{Messages: make([]message, 0, len(msgs))}
		for _, m := range msgs {
			out.Messages = append(out.Messages, message{ID: m.MessageID, Type: m.MessageType, Status: m.MessageStatus, Name: m.MetaData.MessageName, FileType: m.MetaData.FileType})
		}

		return out, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "cloud_sync_status",
		Description: "Report the running or last Garmin Connect sync of this session: its log, result and error. Starts nothing.",
		Annotations: mcpx.ReadOnly("Sync status", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, syncStatusResult, error) {
		state := t.Coordinator.Snapshot()
		out := syncStatusResult{Running: state.Running, Log: state.Log, Result: state.Result, Error: state.Error}

		if out.Log == nil {
			out.Log = []string{}
		}

		if !state.StartedAt.IsZero() {
			out.StartedAt = state.StartedAt.UTC().Format(time.RFC3339)
		}

		if !state.EndedAt.IsZero() {
			out.EndedAt = state.EndedAt.UTC().Format(time.RFC3339)
		}

		return nil, out, nil
	})
}

func (t *Tools) syncTool() mcp.ToolHandlerFor[syncIn, *connect.SyncResult] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in syncIn) (*mcp.CallToolResult, *connect.SyncResult, error) {
		ctx, cancel := t.BindContext(ctx)
		defer cancel()

		lease, err := t.Manager.Acquire(ctx)
		if err != nil {
			return nil, nil, err
		}

		epoch := lease.Epoch()
		if err := lease.Release(); err != nil {
			return nil, nil, err
		}

		up, down := in.Upload == nil || *in.Upload, in.Download == nil || *in.Download
		cloud := t.JobFor(epoch)

		job, _, err := t.Coordinator.JoinOrStart(ctx, connect.SyncOptions{Upload: up, Download: down, Epoch: epoch}, func(ctx context.Context, progress connect.Progress) (*connect.SyncResult, error) {
			return (connect.SyncAction{Cloud: cloud}).Run(ctx, up, down, progress)
		})
		if err != nil {
			return nil, nil, err
		}

		out, err := job.Wait(ctx)

		return nil, out, err
	}
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "connect" }
