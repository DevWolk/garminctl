// Package http adapts settings Actions to the existing local JSON API.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler uses the backend's existing Manager and profile. The server shell
// applies Host/Origin guards, logging and static routing around these handlers.
type Handler struct {
	Manager   *watchsession.Manager
	Profile   *fit.Profile
	Snapshots *settings.SnapshotStore
}

// RegisterRoutes preserves the current settings read, apply and schema paths.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", h.read)
	mux.HandleFunc("POST /api/settings/apply", httpx.Admit(h.Manager.Gate(), h.apply))
	mux.HandleFunc("GET /api/schema", h.schema)
	mux.HandleFunc("GET /api/settings/snapshots", h.snapshots)
	mux.HandleFunc("POST /api/settings/snapshots", httpx.Admit(h.Manager.Gate(), h.snapshot))
	mux.HandleFunc("GET /api/settings/diff", h.diff)
	mux.HandleFunc("GET /api/settings/verify", h.verify)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		rows, err := settings.NewReadAction(h.Profile).Run(ctx, lease.Session(), r.URL.Query().Get("find"))
		if err != nil {
			return nil, err
		}

		return map[string]any{"rows": rows}, nil
	})
}

func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Changes []settings.Change `json:"changes"`
		DryRun  bool              `json:"dryRun"`
	}

	if !httpx.DecodeBody(w, r, &body) {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		action := settings.NewApplyAction(h.Profile)
		if body.DryRun {
			return action.Plan(ctx, lease.Session(), body.Changes)
		}

		return action.RecordPlans(h.Snapshots).Run(ctx, lease.Session(), body.Changes)
	})
}

func (h *Handler) schema(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(context.Context, *watchsession.Lease) (any, error) {
		return settings.NewSchemaAction(h.Profile).Run(r.URL.Query().Get("mesg"))
	})
}

func (h *Handler) snapshots(w http.ResponseWriter, _ *http.Request) {
	snaps, err := settings.NewListSnapshotsAction(h.Snapshots).Run()
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	if snaps == nil {
		snaps = []settings.Snapshot{}
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"snapshots": snaps})
}

func (h *Handler) snapshot(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return settings.NewSnapshotAction(h.Snapshots).Run(ctx, lease.Session())
	})
}

func (h *Handler) diff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return settings.NewDiffAction(h.Profile, h.Snapshots).Run(ctx, lease.Session(), q.Get("from"), q.Get("to"))
	})
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return settings.NewVerifyAction(h.Profile, h.Snapshots).Run(ctx, lease.Session())
	})
}
