// Package http adapts navigation Actions to guarded HTTP routes.
package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler uses the backend's existing watch Manager.
type Handler struct {
	Manager *watchsession.Manager
	Actions navigation.Actions
}

// RegisterRoutes adds the list, GPX upload, course and remove routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/navigation", h.list)
	mux.HandleFunc("POST /api/navigation/gpx", httpx.Admit(h.Manager.Gate(), h.send))
	mux.HandleFunc("POST /api/navigation/course", httpx.Admit(h.Manager.Gate(), h.sendCourse))
	mux.HandleFunc("POST /api/navigation/places", httpx.Admit(h.Manager.Gate(), h.sendPlaces))
	mux.HandleFunc("DELETE /api/navigation", httpx.Admit(h.Manager.Gate(), h.remove))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	h.withWatch(w, r, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.List.Run(ctx, sess)
	})
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, navigation.MaxGPXBytes)
	if !ok {
		return
	}

	h.withWatch(w, r, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.SendGPX.Run(ctx, sess, r.URL.Query().Get("name"), data)
	})
}

func (h *Handler) sendCourse(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, navigation.MaxGPXBytes)
	if !ok {
		return
	}

	h.withWatch(w, r, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.SendCourse.Run(ctx, sess, r.URL.Query().Get("name"), data)
	})
}

func (h *Handler) sendPlaces(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, navigation.MaxGPXBytes)
	if !ok {
		return
	}

	h.withWatch(w, r, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.SendPlaces.Run(ctx, sess, r.URL.Query().Get("name"), data)
	})
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	size, err := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "size: the file size in bytes from the listing")
		return
	}

	h.withWatch(w, r, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.Remove.Run(ctx, sess, r.URL.Query().Get("path"), size)
	})
}

// refusals are the statuses of what navigation refuses.
var refusals = map[navigation.Reason]int{
	navigation.BadFile:     http.StatusBadRequest,
	navigation.Unsupported: http.StatusUnprocessableEntity,
	navigation.Conflict:    http.StatusConflict,
}

func (h *Handler) withWatch(w http.ResponseWriter, r *http.Request, body func(context.Context, *watchsession.Session) (any, error)) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		out, err := body(ctx, lease.Session())
		if refusal, ok := errors.AsType[*navigation.RefusalError](err); ok {
			err = &httpx.StatusError{Status: refusals[refusal.Reason], Err: err}
		}

		return out, err
	})
}
