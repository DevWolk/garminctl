// Package mcp adapts catalog Actions to typed MCP tools.
package mcp

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const storePageSize = 20

// Tools shares the runtime's existing watch owner and request context binding.
type Tools struct {
	Manager     *watchsession.Manager
	Actions     store.Actions
	BindContext mcpx.Binder
}
type storeSearchIn struct {
	Query string `json:"query,omitempty" jsonschema:"words to search for; empty lists by type"`
	Type  string `json:"type,omitempty" jsonschema:"watchface, watch-app, widget, datafield or audio-content-provider-app"`
	Sort  string `json:"sort,omitempty" jsonschema:"mostPopular, highestRated, mostRecent or trending (listing only)"`
	Page  int    `json:"page,omitempty" jsonschema:"page number, 0 for the first"`
}

type storeAppIn struct {
	ID string `json:"id" jsonschema:"store app id (UUID) from store_search or from watch_apps"`
}

// RegisterTools preserves catalog tool schemas, annotations and watch selection.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "store_search",
		Description: "Find Connect IQ apps that suit the connected watch, with install and update status. Works without a watch: the apps are then for any watch. No sign-in needed. Use a result's id with store_app. When more is true, the next page has more results.",
		Annotations: mcpx.ReadOnly("Search Connect IQ store", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in storeSearchIn) (*store.View, error) {
		q := ciqstore.StoreQuery{Keywords: in.Query, Type: in.Type, Sort: in.Sort, Page: in.Page, PageSize: storePageSize}

		return t.Actions.Browse.Run(ctx, true, q)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "store_app",
		Description: "Read app details, version, size, permissions, price, reviews and install status. Works without a watch. Use the Connect IQ phone app to install; cloud_sync downloads queued files.",
		Annotations: mcpx.ReadOnly("Store app details", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in storeAppIn) (*store.Detail, error) {
		return t.Actions.Detail.Run(ctx, true, in.ID)
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "store" }
