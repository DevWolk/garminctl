// Package mcp adapts local music Actions to typed MCP tools.
package mcp

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/music"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tools uses the runtime's shared Manager and lifecycle context binding.
type (
	Tools struct {
		Manager     *watchsession.Manager
		BindContext func(context.Context) (context.Context, context.CancelFunc)
	}
	empty struct{}
	plIn  struct {
		Name   string   `json:"name" jsonschema:"playlist name"`
		Tracks []string `json:"tracks" jsonschema:"watch paths from music_list, in order"`
	}
	addIn struct {
		Name   string `json:"name" jsonschema:"file name with an audio extension: mp3, m4a, aac, wav or flac"`
		Folder string `json:"folder,omitempty" jsonschema:"Music, Podcasts or Audiobooks (default Music)"`
		Data   string `json:"data" jsonschema:"the file's bytes as standard base64, up to 32 MB"`
	}
	removeIn struct {
		Path    string `json:"path" jsonschema:"track or playlist path from music_list"`
		Confirm bool   `json:"confirm,omitempty" jsonschema:"true deletes the file; without it the tool only describes what it would delete"`
	}
	removeResult struct {
		Removed     string `json:"removed,omitempty"`
		WouldRemove string `json:"wouldRemove,omitempty"`
		Bytes       int64  `json:"bytes,omitempty"`
		Note        string `json:"note,omitempty"`
	}
)

// RegisterTools preserves the two music tools, their typed outputs and annotations.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "music_list",
		Description: "List audio files, playlists and streaming app cache sizes. Streaming downloads are excluded. Use track paths with music_playlist.",
		Annotations: mcpx.ReadOnly("List music", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*music.Library, error) {
		return (music.ListAction{}).Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "music_playlist",
		Description: "Write a playlist (Music/<name>.m3u) from tracks already on the watch; an existing playlist of that name is replaced.",
		Annotations: mcpx.Writes("Write playlist", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in plIn) (*music.Playlist, error) {
		return (music.WritePlaylistAction{}).Run(ctx, lease.Session(), in.Name, in.Tracks)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "music_add",
		Description: "Copy an audio file to the watch from base64 content. Tags choose the artist and album folders; an existing file at that place is refused.",
		Annotations: mcpx.Writes("Add music", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in addIn) (*music.Track, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return (music.AddTrackAction{}).Run(ctx, lease.Session(), in.Folder, in.Name, data)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "music_remove",
		Description: "Delete a track or playlist inside Music, Podcasts or Audiobooks. Without confirm it only describes the file; with confirm=true it is deleted.",
		Annotations: mcpx.Writes("Remove music", true, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in removeIn) (removeResult, error) {
		if !in.Confirm {
			entry, err := (music.RemoveTrackAction{}).Preview(ctx, lease.Session(), in.Path)
			if err != nil {
				return removeResult{}, err
			}

			return removeResult{WouldRemove: in.Path, Bytes: entry.Size, Note: "Nothing was deleted. Ask the user, then call again with confirm=true."}, nil
		}

		if err := (music.RemoveTrackAction{}).Run(ctx, lease.Session(), in.Path); err != nil {
			return removeResult{}, err
		}

		return removeResult{Removed: in.Path}, nil
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "music" }
