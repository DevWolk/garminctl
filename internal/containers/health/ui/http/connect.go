package http

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// registerConnect adds the routes for data kept in Garmin Connect.
func (h *Handler) registerConnect(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connect/activities", h.connectActivities)
	mux.HandleFunc("GET /api/connect/activities/{id}", h.connectActivity)
	mux.HandleFunc("PUT /api/connect/activities/{id}", httpx.Admit(h.Manager.Gate(), h.connectUpdate))
	mux.HandleFunc("PUT /api/connect/activities/{id}/sets", httpx.Admit(h.Manager.Gate(), h.connectSets))
	mux.HandleFunc("DELETE /api/connect/activities/{id}", httpx.Admit(h.Manager.Gate(), h.connectDelete))
	mux.HandleFunc("POST /api/connect/import", httpx.Admit(h.Manager.Gate(), h.connectImport))
	mux.HandleFunc("POST /api/health/hydration", httpx.Admit(h.Manager.Gate(), h.hydration))
	mux.HandleFunc("GET /api/health/weight", h.weighIns)
	mux.HandleFunc("DELETE /api/health/weight", httpx.Admit(h.Manager.Gate(), h.deleteWeighIn))
	mux.HandleFunc("GET /api/health/goals", h.goals)
	mux.HandleFunc("GET /api/health/challenges", h.challenges)
	mux.HandleFunc("GET /api/gear", h.gear)
	mux.HandleFunc("PUT /api/gear/{id}/activities/{activity}", httpx.Admit(h.Manager.Gate(), h.linkGear))
	mux.HandleFunc("DELETE /api/gear/{id}/activities/{activity}", httpx.Admit(h.Manager.Gate(), h.linkGear))
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, name+" must be a Garmin Connect id")
		return 0, false
	}

	return id, true
}

func (h *Handler) connectActivities(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	query := health.ConnectQuery{Start: start, Limit: limit, From: q.Get("from"), To: q.Get("to"), Type: q.Get("type"), Search: q.Get("search")}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		list, err := h.Actions.ConnectActivities.Run(ctx, lease.Session(), query)

		return map[string]any{"activities": list}, err
	})
}

func (h *Handler) connectActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.ConnectActivity.Run(ctx, lease.Session(), id)
	})
}

func (h *Handler) connectUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}

	var ch health.ActivityChange
	if !httpx.DecodeBody(w, r, &ch) {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.UpdateActivity.Run(ctx, lease.Session(), id, ch)
	})
}

func (h *Handler) connectSets(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}

	var in struct {
		Sets []health.SetSpec `json:"sets"`
	}

	if !httpx.DecodeBody(w, r, &in) {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.SetExercises.Run(ctx, lease.Session(), id, in.Sets)
	})
}

func (h *Handler) connectDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		act, err := h.Actions.DeleteActivity.Run(ctx, lease.Session(), id)

		return map[string]any{"deleted": act}, err
	})
}

func (h *Handler) connectImport(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, health.MaxImportBytes)
	if !ok {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.Import.Run(ctx, lease.Session(), r.URL.Query().Get("name"), data)
	})
}

func (h *Handler) hydration(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ML   float64 `json:"ml"`
		Date string  `json:"date"`
	}

	if !httpx.DecodeBody(w, r, &in) {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.LogHydration.Run(ctx, lease.Session(), in.ML, in.Date, time.Time{})
	})
}

func (h *Handler) weighIns(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		list, err := h.Actions.WeighIns.Run(ctx, lease.Session(), r.URL.Query().Get("date"))

		return map[string]any{"entries": list}, err
	})
}

func (h *Handler) deleteWeighIn(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "id: the entry id from GET /api/health/weight")
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		entry, err := h.Actions.DeleteWeighIn.Run(ctx, lease.Session(), r.URL.Query().Get("date"), id)

		return map[string]any{"deleted": entry}, err
	})
}

func (h *Handler) goals(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		goals, err := h.Actions.Goals.Run(ctx, lease.Session(), r.URL.Query().Get("status"))

		return map[string]any{"goals": goals}, err
	})
}

func (h *Handler) challenges(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return h.Actions.Challenges.Run(ctx, lease.Session())
	})
}

func (h *Handler) gear(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		gear, err := h.Actions.Gear.Run(ctx, lease.Session())

		return map[string]any{"gear": gear}, err
	})
}

func (h *Handler) linkGear(w http.ResponseWriter, r *http.Request) {
	activity, ok := pathID(w, r, "activity")
	if !ok {
		return
	}

	gearID, unlink := r.PathValue("id"), r.Method == http.MethodDelete

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		if err := h.Actions.LinkGear.Run(ctx, lease.Session(), gearID, activity, unlink); err != nil {
			return nil, err
		}

		return map[string]any{"ok": true, "gear": gearID, "activity": activity, "linked": !unlink}, nil
	})
}
