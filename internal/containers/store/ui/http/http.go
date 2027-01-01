// Package http adapts catalog Actions to the local HTTP API.
package http

import (
	"context"
	"net/http"
	"strconv"

	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler decorates network results only when the shared Manager is connected.
type Handler struct {
	Manager *watchsession.Manager
	Actions store.Actions
}

// RegisterRoutes mounts the two existing read-only catalog endpoints.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/store", h.browse)
	mux.HandleFunc("GET /api/store/apps/{id}", h.detail)
}

func (h *Handler) browse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	query := ciqstore.Query{Keywords: q.Get("q"), Type: q.Get("type"), Sort: q.Get("sort"), Page: page, PageSize: 0}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Browse.Run(ctx, watchsession.OpenWatch, query)
	})
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Detail.Run(ctx, watchsession.OpenWatch, r.PathValue("id"))
	})
}
