package mcpx

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// WatchLease is the lifetime contract of a watch lease.
type WatchLease interface {
	Context() context.Context
	Epoch() watchsession.ConnectionEpoch
	Release() error
}

// WatchOwner admits leases and retires a matching broken connection. Manager
// satisfies it directly.
type WatchOwner[L WatchLease] interface {
	Acquire(context.Context) (L, error)
	DropAt(watchsession.ConnectionEpoch) error
}

// WithWatch scopes a tool body to one lease and optional process-bound context.
// body must use the supplied context and must not retain or release its lease.
// A non-nil body/cleanup error is passed to the SDK, which drops structured out.
func WithWatch[In, Out any, L WatchLease](owner WatchOwner[L], bind func(context.Context) (context.Context, context.CancelFunc), body func(context.Context, L, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if bind != nil {
			bound, cancel := bind(ctx)
			defer cancel()

			ctx = bound
		}

		lease, err := owner.Acquire(ctx)
		if err != nil {
			var zero Out

			return nil, zero, err
		}

		out, err := body(lease.Context(), lease, in)
		if errors.Is(err, device.ErrDisconnected) {
			err = errors.Join(err, owner.DropAt(lease.Epoch()))
		}

		err = errors.Join(err, lease.Release())

		return nil, out, err
	}
}

// Admitter admits work that needs no watch. Manager satisfies it directly.
type Admitter interface {
	Gate() *lifecycle.Gate
}

// WithAccount runs a body that talks to Garmin Connect but not the watch. It
// is admitted like watch work, so maintenance waits for it, but it holds no
// watch lease and works with no watch connected.
func WithAccount[In, Out any](owner Admitter, bind func(context.Context) (context.Context, context.CancelFunc), body func(context.Context, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if bind != nil {
			bound, cancel := bind(ctx)
			defer cancel()

			ctx = bound
		}

		release, err := owner.Gate().Enter(ctx)
		if err != nil {
			var zero Out

			return nil, zero, err
		}
		defer release()

		out, err := body(ctx, in)

		return nil, out, err
	}
}

// ResourceWithWatch reads a resource under a watch lease and returns the
// body's value as JSON text, like WithWatch does for a tool.
func ResourceWithWatch[L WatchLease](owner WatchOwner[L], bind func(context.Context) (context.Context, context.CancelFunc), body func(context.Context, L) (any, error)) mcp.ResourceHandler {
	return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		if bind != nil {
			bound, cancel := bind(ctx)
			defer cancel()

			ctx = bound
		}

		lease, err := owner.Acquire(ctx)
		if err != nil {
			return nil, err
		}

		value, err := body(lease.Context(), lease)
		if errors.Is(err, device.ErrDisconnected) {
			err = errors.Join(err, owner.DropAt(lease.Epoch()))
		}

		if err = errors.Join(err, lease.Release()); err != nil {
			return nil, err
		}

		return JSONResource(req.Params.URI, value)
	}
}

// JSONResource returns value as the JSON text of a resource.
func JSONResource(uri string, value any) (*mcp.ReadResourceResult, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}

	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(data)}}}, nil
}

// ReadOnly marks tools that leave watch/account data unchanged.
func ReadOnly(title string, network bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: new(network)}
}

// Writes marks tools that change watch/account data.
func Writes(title string, destructive, network bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: new(destructive), OpenWorldHint: new(network)}
}
