package mcpx

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Binder adds the lifetime of the backend to the context of one call.
type Binder func(context.Context) (context.Context, context.CancelFunc)

// WithWatch lends the watch to a tool. An error drops the answer of body.
func WithWatch[In, Out any](watch *watchsession.Manager, bind Binder, body func(context.Context, *watchsession.Session, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		ctx, cancel := bind(ctx)
		defer cancel()

		out, err := watch.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (Out, error) { return body(ctx, sess, in) })

		return nil, out, err
	}
}

// Admitter admits work that needs no watch. Manager satisfies it directly.
type Admitter interface {
	Gate() *lifecycle.Gate
}

// WithAccount runs a body that is lent no watch: it talks to Garmin Connect, or
// borrows the watch itself for a part of its work. It is admitted like work with the
// watch, so a shutdown waits for it, and it works with no watch connected.
func WithAccount[In, Out any](owner Admitter, bind Binder, body func(context.Context, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		ctx, cancel := bind(ctx)
		defer cancel()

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

// ResourceWithWatch lends the watch to a resource and returns what body returns
// as JSON text.
func ResourceWithWatch(watch *watchsession.Manager, bind Binder, body func(context.Context, *watchsession.Session) (any, error)) mcp.ResourceHandler {
	return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		ctx, cancel := bind(ctx)
		defer cancel()

		value, err := watch.Use(ctx, body)
		if err != nil {
			return nil, err
		}

		return JSONResource(req.Params.URI, value)
	}
}

// ResourceWithAccount is ResourceWithWatch for a body that talks to Garmin Connect
// but not the watch, as WithAccount is for a tool.
func ResourceWithAccount(owner Admitter, bind Binder, body func(context.Context) (any, error)) mcp.ResourceHandler {
	return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		ctx, cancel := bind(ctx)
		defer cancel()

		release, err := owner.Gate().Enter(ctx)
		if err != nil {
			return nil, err
		}
		defer release()

		value, err := body(ctx)
		if err != nil {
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
