// Package mcp adapts watch Actions and file operations to typed MCP tools.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const maxDecodedMsgs = 400

// Tools registers watch tools using the backend's existing watch owner.
// BindContext supplies the backend lifetime as well as caller cancellation.
type Tools struct {
	Manager     *watchsession.Manager
	Profile     *fit.Profile
	AppCount    watch.AppCount
	BindContext func(context.Context) (context.Context, context.CancelFunc)
}

type empty struct{}

type listIn struct {
	Path string `json:"path" jsonschema:"directory on the watch, e.g. GARMIN/Activity; empty for the storage root"`
}

type decodeIn struct {
	Path    string `json:"path" jsonschema:"file path on the watch, e.g. GARMIN/Sports/WalkingWalk.fit"`
	Message string `json:"message,omitempty" jsonschema:"return only messages with this name or number, e.g. record or 20"`
	Offset  int    `json:"offset,omitempty" jsonschema:"skip this many of the matching messages"`
	Limit   int    `json:"limit,omitempty" jsonschema:"return at most this many messages (default and maximum 400)"`
}

type deleteIn struct {
	Path    string `json:"path" jsonschema:"file path on the watch, e.g. GARMIN/Sports/WalkingWalk.fit"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"true deletes the file; without it the tool only describes what it would delete"`
}

type deletedResult struct {
	Deleted     string `json:"deleted,omitempty"`
	WouldDelete string `json:"wouldDelete,omitempty"`
	Bytes       int64  `json:"bytes,omitempty"`
	Note        string `json:"note,omitempty"`
}

type backupIn struct {
	Skip []string `json:"skip,omitempty" jsonschema:"top-level folders to leave out; default Music, Podcasts and Audiobooks"`
}

// MCP output schemas must be objects, so list results are wrapped.
type filesResult struct {
	Entries []device.Entry `json:"entries"`
}

type messagesResult struct {
	Messages  []fit.NamedMessage `json:"messages"`
	Total     int                `json:"total" jsonschema:"messages that match the filter, before offset and limit"`
	Truncated bool               `json:"truncated,omitempty"`
}

// RegisterTools preserves the four watch tools and their schema metadata.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_info",
		Description: "Read the connected watch's model, unit ID, software, app count, pending files and storage.",
		Annotations: mcpx.ReadOnly("Watch summary", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*watch.Summary, error) {
		return watch.NewSummaryAction(t.Profile, t.AppCount).Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_list_files",
		Description: "List watch files with names, sizes and modification times. Use their paths with watch_decode_fit or watch_delete_file.",
		Annotations: mcpx.ReadOnly("List watch files", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in listIn) (filesResult, error) {
		entries, err := lease.Session().List(ctx, in.Path)
		return filesResult{Entries: entries}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_decode_fit",
		Description: "Decode a watch FIT file into named messages and fields. Undocumented fields use numbers. Returns up to 400 messages; filter by message and page with offset and limit.",
		Annotations: mcpx.ReadOnly("Decode FIT file", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in decodeIn) (messagesResult, error) {
		msgs, err := watch.NewDecodeAction(t.Profile).Run(ctx, lease.Session(), in.Path)
		if err != nil {
			return messagesResult{}, err
		}

		return pageMessages(msgs, in)
	}))
	srv.Narrow("watch_decode_fit", "Pass message to return one kind of message, and offset and limit to read it in pages.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_delete_file",
		Description: "Delete one watch file, including a pending file in GARMIN/NewFiles. Without confirm it only describes the file; with confirm=true the file is deleted and there is no undo. Use watch_remove_app for apps.",
		Annotations: mcpx.Writes("Delete watch file", true, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in deleteIn) (deletedResult, error) {
		if !in.Confirm {
			entry, err := lease.Session().Stat(ctx, in.Path)
			if err != nil {
				return deletedResult{}, err
			}

			if entry.Dir {
				return deletedResult{}, fmt.Errorf("%s is a folder; only files can be deleted", in.Path)
			}

			return deletedResult{WouldDelete: in.Path, Bytes: entry.Size, Note: "Nothing was deleted. Ask the user, then call again with confirm=true."}, nil
		}

		if err := lease.Session().DeleteFile(ctx, in.Path); err != nil {
			return deletedResult{}, err
		}

		return deletedResult{Deleted: in.Path}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "watch_backup",
		Description: "Copy the watch's files into a new folder on the computer, under garminctl's cache directory, and return its path. The watch is busy until the copy ends.",
		Annotations: mcpx.ReadOnly("Back up the watch", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in backupIn) (*backupResult, error) {
		return t.backup(ctx, lease.Session(), in.Skip)
	}))
}

// RegisterResources offers the watch summary as a resource.
func (t *Tools) RegisterResources(srv *mcpx.Server) {
	srv.AddResource(&mcp.Resource{
		URI:         "garminctl://watch/summary",
		Name:        "watch-summary",
		Title:       "Watch summary",
		Description: "The connected watch's model, software, app count, pending files and storage, as watch_info returns them.",
		MIMEType:    "application/json",
	}, mcpx.ResourceWithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return watch.NewSummaryAction(t.Profile, t.AppCount).Run(ctx, lease.Session())
	}))
}

type backupResult struct {
	Destination string `json:"destination"`
	Files       int    `json:"files"`
	Bytes       int    `json:"bytes"`
	Skipped     int    `json:"skipped"`
}

// backup copies the watch into a new directory of the cache. The directory
// is chosen here, never by the caller, so the tool cannot write elsewhere.
func (t *Tools) backup(ctx context.Context, sess *watchsession.Session, skip []string) (*backupResult, error) {
	if skip == nil {
		skip = []string{"Music", "Podcasts", "Audiobooks"}
	}

	parent := filepath.Join(paths.Cache(), "backups")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp(parent, time.Now().Format("20060102-150405")+"-*")
	if err != nil {
		return nil, err
	}

	out := &backupResult{Destination: dir}
	observer := watch.BackupObserver{Skipped: func(string, error) { out.Skipped++ }}

	res, err := watch.NewBackupAction(sess, observer).Run(ctx, watch.BackupRequest{Destination: dir, Skip: skip})
	if err != nil {
		return nil, err
	}

	out.Files, out.Bytes = res.Files, res.Bytes

	return out, nil
}

// pageMessages filters decoded messages and returns one page of them.
func pageMessages(msgs []fit.NamedMessage, in decodeIn) (messagesResult, error) {
	if in.Offset < 0 || in.Limit < 0 {
		return messagesResult{}, errors.New("offset and limit must not be negative")
	}

	if in.Message != "" {
		kept := msgs[:0:0]

		for _, m := range msgs {
			if strings.EqualFold(m.Name, in.Message) || strconv.Itoa(int(m.Num)) == in.Message {
				kept = append(kept, m)
			}
		}

		msgs = kept
	}

	limit := in.Limit
	if limit == 0 || limit > maxDecodedMsgs {
		limit = maxDecodedMsgs
	}

	out := messagesResult{Total: len(msgs)}
	msgs = msgs[min(in.Offset, len(msgs)):]

	if len(msgs) > limit {
		msgs, out.Truncated = msgs[:limit], true
	}

	out.Messages = msgs
	if out.Messages == nil {
		out.Messages = []fit.NamedMessage{}
	}

	return out, nil
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "watch" }
