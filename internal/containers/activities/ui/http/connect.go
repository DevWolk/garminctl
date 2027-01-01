package http

import (
	"context"
	"net/http"
	"strconv"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
)

// registerConnect adds the routes for activities and gear kept in Garmin Connect.
func (h *Handler) registerConnect(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connect/activities", h.connectActivities)
	mux.HandleFunc("GET /api/connect/activities/{id}", h.connectActivity)
	mux.HandleFunc("PUT /api/connect/activities/{id}", httpx.Admit(h.Manager.Gate(), h.connectUpdate))
	mux.HandleFunc("PUT /api/connect/activities/{id}/sets", httpx.Admit(h.Manager.Gate(), h.connectSets))
	mux.HandleFunc("DELETE /api/connect/activities/{id}", httpx.Admit(h.Manager.Gate(), h.connectDelete))
	mux.HandleFunc("POST /api/connect/import", httpx.Admit(h.Manager.Gate(), h.connectImport))
	mux.HandleFunc("GET /api/gear", h.gear)
	mux.HandleFunc("PUT /api/gear/{id}/activities/{activity}", httpx.Admit(h.Manager.Gate(), h.linkGear))
	mux.HandleFunc("DELETE /api/gear/{id}/activities/{activity}", httpx.Admit(h.Manager.Gate(), h.linkGear))
}

func (h *Handler) connectActivities(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	query := activities.ConnectQuery{Start: start, Limit: limit, From: q.Get("from"), To: q.Get("to"), Type: q.Get("type"), Search: q.Get("search")}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		list, err := h.Actions.ConnectActivities.Run(ctx, query)

		return map[string]any{"activities": list}, err
	})
}

func (h *Handler) connectActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.ConnectActivity.Run(ctx, id)
	})
}

func (h *Handler) connectUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	var ch activities.ActivityChange
	if !httpx.DecodeBody(w, r, &ch) {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.UpdateActivity.Run(ctx, id, ch)
	})
}

func (h *Handler) connectSets(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	var in struct {
		Sets []activities.SetSpec `json:"sets"`
	}

	if !httpx.DecodeBody(w, r, &in) {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.SetExercises.Run(ctx, id, in.Sets)
	})
}

func (h *Handler) connectDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		act, err := h.Actions.DeleteActivity.Run(ctx, id)

		return map[string]any{"deleted": act}, err
	})
}

func (h *Handler) connectImport(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, activities.MaxImportBytes)
	if !ok {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Import.Run(ctx, r.URL.Query().Get("name"), data)
	})
}

func (h *Handler) gear(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		gear, err := h.Actions.Gear.Run(ctx)

		return map[string]any{"gear": gear}, err
	})
}

func (h *Handler) linkGear(w http.ResponseWriter, r *http.Request) {
	activity, ok := httpx.PathID(w, r, "activity")
	if !ok {
		return
	}

	gearID, unlink := r.PathValue("id"), r.Method == http.MethodDelete

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		if err := h.Actions.LinkGear.Run(ctx, gearID, activity, unlink); err != nil {
			return nil, err
		}

		return map[string]any{"ok": true, "gear": gearID, "activity": activity, "linked": !unlink}, nil
	})
}
