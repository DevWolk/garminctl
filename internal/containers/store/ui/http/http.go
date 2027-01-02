// Package http offers the store actions as routes.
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

// Handler has the watch and the actions of the feature.
type Handler struct {
	Manager *watchsession.Manager
	Actions store.Actions
}

// RegisterRoutes adds the routes for the store.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/store", h.browse)
	mux.HandleFunc("GET /api/store/apps/{id}", h.detail)
}

func (h *Handler) browse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	query := ciqstore.Query{Keywords: q.Get("q"), Type: q.Get("type"), Sort: q.Get("sort"), Page: page, PageSize: 0}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Browse.Run(ctx, watchsession.ConnectedWatch, query)
	})
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Detail.Run(ctx, watchsession.ConnectedWatch, r.PathValue("id"))
	})
}
