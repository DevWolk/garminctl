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

// Tools has the actions of the store.
type Tools struct{ Actions store.Actions }

type storeSearchIn struct {
	Query string `json:"query,omitempty" jsonschema:"words to search for; empty lists by type"`
	Type  string `json:"type,omitempty" jsonschema:"watchface, watch-app, widget, datafield or audio-content-provider-app"`
	Sort  string `json:"sort,omitempty" jsonschema:"mostPopular, highestRated, mostRecent or trending (listing only)"`
	Page  int    `json:"page,omitempty" jsonschema:"page number, 0 for the first"`
}

type storeSearchResult struct {
	Total      int         `json:"total"`
	More       bool        `json:"more" jsonschema:"another page may follow"`
	Apps       []store.App `json:"apps"`
	WatchError string      `json:"watchError,omitempty" jsonschema:"why matching with the watch failed: compatible and installed may then be wrong, and the apps may be for any watch"`
}

type storeAppIn struct {
	ID string `json:"id" jsonschema:"store app id (UUID) from store_search or from watch_apps"`
}

// RegisterTools adds the tools of the store.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "store_search",
		Description: "Find Connect IQ apps that suit the connected watch, with install and update status. Works without a watch: the apps are then for any watch. No sign-in needed. Use a result's id with store_app for its description and news. When more is true, the next page has more results.",
		Annotations: mcpx.ReadOnly("Search Connect IQ store", mcpx.Online),
	}, func(ctx context.Context, in storeSearchIn) (storeSearchResult, error) {
		q := ciqstore.Query{Keywords: in.Query, Type: in.Type, Sort: in.Sort, Page: in.Page, PageSize: storePageSize}

		view, err := t.Actions.Browse.Run(ctx, watchsession.AnyWatch, q)
		if err != nil {
			return storeSearchResult{}, err
		}

		// Texts and icons are most of a page; store_app has them for one app.
		for i := range view.Apps {
			app := &view.Apps[i]
			app.Description, app.WhatsNew, app.IconURL = "", "", ""
		}

		return storeSearchResult{Total: view.Total, More: view.More, Apps: view.Apps, WatchError: view.WatchError}, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "store_app",
		Description: "Read app details, version, size, permissions, price, reviews and install status. Works without a watch. Use the Connect IQ phone app to install; cloud_sync downloads queued files.",
		Annotations: mcpx.ReadOnly("Store app details", mcpx.Online),
	}, func(ctx context.Context, in storeAppIn) (*store.Detail, error) {
		return t.Actions.Detail.Run(ctx, watchsession.AnyWatch, in.ID)
	})
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "store" }
