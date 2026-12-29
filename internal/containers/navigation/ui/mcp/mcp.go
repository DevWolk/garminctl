// Package mcp adapts navigation Actions to typed MCP tools.
package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools uses the runtime's shared Manager and lifecycle context binding.
type (
	Tools struct {
		Manager     *watchsession.Manager
		Actions     navigation.Actions
		BindContext mcpx.Binder
	}
	empty  struct{}
	sendIn struct {
		Name string `json:"name" jsonschema:"file name; letters, digits and ._-() are kept, other characters become _"`
		Data string `json:"data" jsonschema:"the GPX file as standard base64, up to 25 MB"`
	}
	removeIn struct {
		Path    string `json:"path" jsonschema:"path from navigation_list"`
		Size    int64  `json:"size" jsonschema:"size in bytes from navigation_list; a file that changed since is not removed"`
		Confirm bool   `json:"confirm,omitempty" jsonschema:"true deletes the file; without it the tool only describes what it would delete"`
	}
	removeResult struct {
		Removed     string `json:"removed,omitempty"`
		WouldRemove string `json:"wouldRemove,omitempty"`
		Bytes       int64  `json:"bytes"`
		What        string `json:"what"`
		Note        string `json:"note,omitempty"`
	}
)

// RegisterTools adds the navigation tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "navigation_list",
		Description: "List GPX files still in the GPX input folder, courses and saved-locations files with location names; warning says when the watch takes no courses. Positions are not listed.",
		Annotations: mcpx.ReadOnly("List navigation files", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*navigation.Library, error) {
		return t.Actions.List.Run(ctx, lease.Session())
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "navigation_send_gpx",
		Description: "Copy a GPX 1.1 file to the folder the watch declares for GPX input. The watch reads it when unplugged but may ignore it; navigation_list shows whether the file is still waiting. The file is checked (no DOCTYPE, coordinates in range, at least 2 points per track and route) and written unchanged; an existing file is never replaced.",
		Annotations: mcpx.Writes("Send GPX", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in sendIn) (*navigation.SentGPX, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return t.Actions.SendGPX.Run(ctx, lease.Session(), in.Name, data)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "navigation_send_course",
		Description: "Turn the track, or else the route, of a GPX file into a FIT course file and copy it to the folder the watch declares for courses. Refuses a watch that declares none (FIT_TYPE_6), such as one without course navigation. The file must hold exactly one track, or one route when it has no track. Named route points and waypoints within 50 m of the path become course points. The watch reads the file when unplugged but may ignore it.",
		Annotations: mcpx.Writes("Send course", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in sendIn) (*navigation.SentCourse, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return t.Actions.SendCourse.Run(ctx, lease.Session(), in.Name, data)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "navigation_send_places",
		Description: "Turn the waypoints of a GPX file into a saved-locations file and copy it to the folder the watch declares for them. The file asks the watch to add the places to its saved locations. Refuses a watch that declares no such input (FIT_TYPE_8) and a GPX file without waypoints. Names are cut to 15 bytes; shortened lists the ones that were longer. The watch reads the file when unplugged but may ignore it.",
		Annotations: mcpx.Writes("Send places", false, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in sendIn) (*navigation.SentPlaces, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return t.Actions.SendPlaces.Run(ctx, lease.Session(), in.Name, data)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "navigation_remove",
		Description: "Delete one file navigation_list listed: a waiting GPX file, a course, a saved-locations file still waiting, or the watch's own one (which removes every saved location). Without confirm it only describes the file; with confirm=true it is deleted if its size still matches.",
		Annotations: mcpx.Writes("Remove navigation file", true, false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in removeIn) (removeResult, error) {
		if !in.Confirm {
			r, err := t.Actions.Remove.Preview(ctx, lease.Session(), in.Path)
			if err != nil {
				return removeResult{}, err
			}

			return removeResult{WouldRemove: r.Path, Bytes: r.Size, What: r.What, Note: "Nothing was deleted. Ask the user, then call again with confirm=true."}, nil
		}

		r, err := t.Actions.Remove.Run(ctx, lease.Session(), in.Path, in.Size)
		if err != nil {
			return removeResult{}, err
		}

		return removeResult{Removed: r.Path, Bytes: r.Size, What: r.What}, nil
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "navigation" }
