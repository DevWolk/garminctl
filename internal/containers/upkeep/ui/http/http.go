// Package http offers the upkeep actions as routes.
package http

import (
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler has the watch and the actions of the feature.
type Handler struct {
	Manager *watchsession.Manager
	Actions upkeep.Actions
}

// RegisterRoutes adds the routes for the crashes, the storage and the satellite data.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/upkeep/crashes", h.crashes)
	mux.HandleFunc("GET /api/upkeep/storage", h.storage)
	mux.HandleFunc("POST /api/upkeep/free-space", httpx.Admit(h.Manager.Gate(), h.freeSpace))
	mux.HandleFunc("GET /api/upkeep/satellite", h.satellite)
	mux.HandleFunc("POST /api/upkeep/satellite", httpx.Admit(h.Manager.Gate(), h.satelliteUpdate))
}

func (h *Handler) crashes(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, h.Actions.Crashes.Run)
}

func (h *Handler) storage(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, h.Actions.Storage.Run)
}

func (h *Handler) freeSpace(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, h.Actions.FreeSpace.Run)
}

func (h *Handler) satellite(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, h.Actions.SatelliteStatus.Run)
}

func (h *Handler) satelliteUpdate(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), h.Actions.SatelliteUpdate.Run)
}
