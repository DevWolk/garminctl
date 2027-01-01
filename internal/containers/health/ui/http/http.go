// Package http offers the health actions as routes.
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

// Handler lends the gate of the Manager; no route here needs the watch.
type Handler struct {
	Manager *watchsession.Manager
	Actions health.Actions
}

// RegisterRoutes adds the health routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health/daily", h.healthDaily)
	mux.HandleFunc("GET /api/health/day", h.healthDay)
	mux.HandleFunc("GET /api/health/extras", h.healthExtras)
	mux.HandleFunc("POST /api/health/weight", httpx.Admit(h.Manager.Gate(), h.healthWeight))
	mux.HandleFunc("POST /api/health/hydration", httpx.Admit(h.Manager.Gate(), h.hydration))
	mux.HandleFunc("GET /api/health/weight", h.weighIns)
	mux.HandleFunc("DELETE /api/health/weight", httpx.Admit(h.Manager.Gate(), h.deleteWeighIn))
	mux.HandleFunc("GET /api/health/goals", h.goals)
	mux.HandleFunc("GET /api/health/challenges", h.challenges)
}

func (h *Handler) healthDaily(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		if days > health.DefaultDays {
			return h.Actions.History.Run(ctx, days)
		}

		return h.Actions.Daily.Run(ctx, days)
	})
}

func (h *Handler) healthExtras(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Extras.Run(ctx, health.AllExtras...)
	})
}

func (h *Handler) healthWeight(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kg float64 `json:"kg"`
	}

	if !httpx.DecodeBody(w, r, &in) {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		if err := h.Actions.LogWeight.Run(ctx, in.Kg, time.Time{}); err != nil {
			return nil, err
		}

		return map[string]any{"ok": true, "kg": in.Kg}, nil
	})
}

func (h *Handler) healthDay(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Day.Run(ctx, r.URL.Query().Get("date"), health.AllMeasures...)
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

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.LogHydration.Run(ctx, in.ML, in.Date, time.Time{})
	})
}

func (h *Handler) weighIns(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		list, err := h.Actions.WeighIns.Run(ctx, r.URL.Query().Get("date"))

		return map[string]any{"entries": list}, err
	})
}

func (h *Handler) deleteWeighIn(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "id: the entry id from GET /api/health/weight")
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		entry, err := h.Actions.DeleteWeighIn.Run(ctx, r.URL.Query().Get("date"), id)

		return map[string]any{"deleted": entry}, err
	})
}

func (h *Handler) goals(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		goals, err := h.Actions.Goals.Run(ctx, r.URL.Query().Get("status"))

		return map[string]any{"goals": goals}, err
	})
}

func (h *Handler) challenges(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Challenges.Run(ctx)
	})
}
