// Package http offers the activities actions as routes.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler has the watch and the actions of the feature.
type Handler struct {
	Manager *watchsession.Manager
	Actions activities.Actions
}

// RegisterRoutes adds the routes for activities and gear.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health/activities", h.healthActivities)
	mux.HandleFunc("GET /api/health/activities/{name}", h.healthActivity)
	mux.HandleFunc("GET /api/health/activities/{name}/export", h.healthActivityExport)
	h.registerConnect(mux)
}

func (h *Handler) healthActivities(w http.ResponseWriter, r *http.Request) {
	out, err := h.Actions.ListActivities.Run(r.Context(), activities.ListQuery{Wait: r.URL.Query().Get("wait") == "1"})
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) healthActivity(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.ReadActivity.Run(ctx, sess, r.PathValue("name"), activities.PagePoints)
	})
}

// healthActivityExport downloads one activity as GPX, TCX or CSV (?format=,
// default gpx).
func (h *Handler) healthActivityExport(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		out, err := h.Actions.ExportActivity.Run(ctx, sess, r.PathValue("name"), r.URL.Query().Get("format"))
		if err != nil {
			return nil, err
		}

		return httpx.Download{Name: out.Name, MediaType: out.MediaType, Data: out.Data}, nil
	})
}
