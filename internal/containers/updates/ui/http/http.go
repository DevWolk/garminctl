// Package http offers the update actions as routes.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler has the watch and the actions of the feature.
type Handler struct {
	Manager *watchsession.Manager
	Actions updates.Actions
}

// RegisterRoutes adds the routes for the updates of the watch and its apps.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/updates/software", h.softwareUpdates)
	mux.HandleFunc("POST /api/updates/software/install", httpx.Admit(h.Manager.Gate(), h.install))
	mux.HandleFunc("GET /api/updates/apps", h.appUpdates)
	mux.HandleFunc("GET /api/software", h.inventory)
	mux.HandleFunc("DELETE /api/updates/software", httpx.Admit(h.Manager.Gate(), h.removeFile))
}

func (h *Handler) softwareUpdates(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.CheckSoftware.Run(ctx, 0)
	})
}

func (h *Handler) install(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PartNumber string `json:"partNumber"`
	}
	if !httpx.DecodeBody(w, r, &body) {
		return
	}

	if body.PartNumber == "" {
		httpx.WriteError(w, http.StatusBadRequest, "partNumber required")
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.InstallSoftware.Run(ctx, body.PartNumber)
	})
}

func (h *Handler) removeFile(w http.ResponseWriter, r *http.Request) {
	part := r.URL.Query().Get("part")
	if part == "" {
		httpx.WriteError(w, http.StatusBadRequest, "part: the part number of an offered update")
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.RemoveUpdateFile.Run(ctx, part)
	})
}

func (h *Handler) appUpdates(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), h.Actions.CheckApps.Run)
}

func (h *Handler) inventory(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, h.Actions.Inventory.Run)
}
