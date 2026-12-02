// Package http adapts upkeep Actions to guarded HTTP routes.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler uses the backend's existing watch Manager.
type Handler struct {
	Manager   *watchsession.Manager
	Satellite func() upkeep.SatelliteConfig
	CacheDir  func() string
}

// RegisterRoutes adds the crash, storage, free-space and satellite routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/upkeep/crashes", h.crashes)
	mux.HandleFunc("GET /api/upkeep/storage", h.storage)
	mux.HandleFunc("POST /api/upkeep/free-space", httpx.Admit(h.Manager.Gate(), h.freeSpace))
	mux.HandleFunc("GET /api/upkeep/satellite", h.satellite)
	mux.HandleFunc("POST /api/upkeep/satellite", httpx.Admit(h.Manager.Gate(), h.satelliteUpdate))
}

func (h *Handler) crashes(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (upkeep.CrashesAction{}).Run(ctx, lease.Session())
	})
}

func (h *Handler) storage(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (upkeep.StorageAction{}).Run(ctx, lease.Session())
	})
}

func (h *Handler) freeSpace(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (upkeep.FreeSpaceAction{CacheDir: h.CacheDir()}).Run(ctx, lease.Session())
	})
}

func (h *Handler) satellite(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (upkeep.SatelliteStatusAction{Config: h.Satellite()}).Run(ctx, lease.Session())
	})
}

func (h *Handler) satelliteUpdate(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (upkeep.SatelliteUpdateAction{Config: h.Satellite()}).Run(ctx, lease.Session())
	})
}
