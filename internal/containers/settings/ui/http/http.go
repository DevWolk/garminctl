// Package http adapts settings Actions to the existing local JSON API.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler uses the backend's existing Manager. The server shell
// applies Host/Origin guards, logging and static routing around these handlers.
type Handler struct {
	Manager *watchsession.Manager
	Actions settings.Actions
}

// RegisterRoutes preserves the current settings read, apply and schema paths.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", h.read)
	mux.HandleFunc("POST /api/settings/apply", httpx.Admit(h.Manager.Gate(), h.apply))
	mux.HandleFunc("GET /api/schema", h.schema)
	mux.HandleFunc("GET /api/settings/screens", h.screens)
	mux.HandleFunc("GET /api/settings/snapshots", h.snapshots)
	mux.HandleFunc("POST /api/settings/snapshots", httpx.Admit(h.Manager.Gate(), h.snapshot))
	mux.HandleFunc("GET /api/settings/diff", h.diff)
	mux.HandleFunc("GET /api/settings/verify", h.verify)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		rows, err := h.Actions.Read.Run(ctx, sess, r.URL.Query().Get("find"))
		if err != nil {
			return nil, err
		}

		return map[string]any{"rows": rows}, nil
	})
}

func (h *Handler) screens(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		profiles, err := h.Actions.Screens.Run(ctx, sess, r.URL.Query().Get("find"))
		if err != nil {
			return nil, err
		}

		return map[string]any{"profiles": profiles}, nil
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

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		if body.DryRun {
			return h.Actions.Apply.Preview(ctx, sess, body.Changes)
		}

		return h.Actions.Apply.Run(ctx, sess, body.Changes)
	})
}

func (h *Handler) schema(w http.ResponseWriter, r *http.Request) {
	fields, err := h.Actions.Schema.Run(r.URL.Query().Get("mesg"))
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, fields)
}

func (h *Handler) snapshots(w http.ResponseWriter, _ *http.Request) {
	snaps, err := h.Actions.ListSnapshots.Run()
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
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.Snapshot.Run(ctx, sess)
	})
}

func (h *Handler) diff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	diff, err := h.Actions.Diff.Run(r.Context(), q.Get("from"), q.Get("to"))
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, diff)
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.Verify.Run(ctx, sess)
	})
}
