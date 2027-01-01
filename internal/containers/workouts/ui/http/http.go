// Package http adapts workout Actions to the existing guarded HTTP API.
package http

import (
	"context"
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	noteKey   = "note"
	pulledKey = "pulled"
)

// Handler borrows the process Manager.
type Handler struct {
	Manager *watchsession.Manager
	Actions workouts.Actions
}

// RegisterRoutes preserves the workout routes and mutating admission.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/workouts", h.workoutsList)
	mux.HandleFunc("POST /api/workouts", httpx.Admit(h.Manager.Gate(), h.workoutsCreate))
	mux.HandleFunc("POST /api/workouts/{id}/send", httpx.Admit(h.Manager.Gate(), h.workoutsSend))
	mux.HandleFunc("DELETE /api/workouts/{id}", httpx.Admit(h.Manager.Gate(), h.workoutsDelete))
	mux.HandleFunc("POST /api/workouts/preview", httpx.Admit(h.Manager.Gate(), h.workoutsPreview))
	mux.HandleFunc("GET /api/workouts/exercises", h.exercises)
}

// ---------- workouts ----------

// exercises lists every exercise Garmin Connect knows; it needs neither the watch nor the account.
func (h *Handler) exercises(w http.ResponseWriter, _ *http.Request) {
	list, err := h.Actions.FindExercises.Run(workouts.ExerciseQuery{})
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"exercises": list})
}

func (h *Handler) workoutsList(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.List.Run(ctx, 0) // default page
	})
}

type workoutReq struct {
	Spec  workouts.WorkoutSpec `json:"spec"`
	Send  bool                 `json:"send"`  // queue it for the watch through Connect
	Local bool                 `json:"local"` // write the FIT straight to the watch instead of Connect
}

func (h *Handler) workoutsPreview(w http.ResponseWriter, r *http.Request) {
	var req workoutReq
	if !httpx.DecodeBody(w, r, &req) {
		return
	}

	preview, err := h.Actions.Create.Preview(req.Spec)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, preview)
}

func (h *Handler) workoutsCreate(w http.ResponseWriter, r *http.Request) {
	var req workoutReq
	if !httpx.DecodeBody(w, r, &req) {
		return
	}

	if req.Local {
		httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
			p, err := h.Actions.WriteLocal.Run(ctx, sess, &req.Spec)
			if err != nil {
				return nil, err
			}

			return map[string]any{"path": p, noteKey: "Workout file written to GARMIN/NewFiles; unplug the watch and find it under Training > Workouts."}, nil
		})

		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		if req.Send { // without a watch nothing is saved, so a repeated request makes no second workout
			if _, err := h.Manager.Connect(ctx); err != nil {
				return nil, err
			}
		}

		wk, err := h.Actions.Create.Run(ctx, &req.Spec)
		if err != nil {
			return nil, err
		}

		res := map[string]any{"workout": wk}
		if !req.Send {
			res[noteKey] = "Saved in Garmin Connect."

			return res, nil
		}

		pulled, err := h.Actions.Send.Run(ctx, wk.ID, wk.Name)

		res[pulledKey] = pulled
		res[noteKey] = "Saved in Garmin Connect. " + sendNote(pulled, err)

		return res, nil
	})
}

// sendNote tells what became of the workout that Connect was asked to queue; err is what
// ended its delivery.
func sendNote(pulled []workouts.PulledFile, err error) string {
	workout := workouts.OutcomeOf(pulled)

	switch {
	case workout.Failure != "":
		return "The delivery to the watch is not complete: " + workout.Failure + ". Sync later to try again."
	case err != nil && !workout.Written:
		return "Sending to the watch failed: " + err.Error() + "."
	}

	note := "Queued for the watch; Sync later or let the phone deliver it."
	if workout.Written {
		note = "Written to the watch; unplug it to see the workout under Training > Workouts."
	}

	if workout.Waited != "" {
		note += " Another file from the queue was not delivered: " + workout.Waited + "."
	}

	return note
}

func (h *Handler) workoutsSend(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		pulled, err := h.Actions.Send.Run(ctx, id, r.URL.Query().Get("name"))
		if len(pulled) == 0 && err != nil {
			return nil, err
		}

		return map[string]any{pulledKey: pulled, noteKey: sendNote(pulled, err)}, nil
	})
}

func (h *Handler) workoutsDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return map[string]any{"ok": true}, h.Actions.Delete.Run(ctx, id)
	})
}
