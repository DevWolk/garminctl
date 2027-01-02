// Package http offers the Garmin Connect actions as routes.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler has the watch and the actions of the feature.
type Handler struct {
	Manager *watchsession.Manager
	Actions connect.Actions
}

// RegisterRoutes adds the routes for the account, its settings, the queue and the sync.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cloud/status", h.cloudStatus)
	mux.HandleFunc("POST /api/cloud/login", httpx.Admit(h.Manager.Gate(), h.cloudLogin))
	mux.HandleFunc("POST /api/cloud/mfa", httpx.Admit(h.Manager.Gate(), h.cloudMFA))
	mux.HandleFunc("POST /api/cloud/logout", httpx.Admit(h.Manager.Gate(), h.cloudLogout))
	mux.HandleFunc("POST /api/cloud/sync", httpx.Admit(h.Manager.Gate(), h.cloudSyncStart))
	mux.HandleFunc("GET /api/cloud/sync", h.cloudSyncState)
	mux.HandleFunc("GET /api/cloud/messages", h.cloudMessages)
	mux.HandleFunc("GET /api/cloud/settings", h.cloudSettings)
	mux.HandleFunc("PUT /api/cloud/settings", httpx.Admit(h.Manager.Gate(), h.cloudSettingsPut))
}

// snapshot is the state of the sync as the page reads it.
func snapshot(state connect.SyncSnapshot) map[string]any {
	return map[string]any{"running": state.Running, "startedAt": state.StartedAt, "endedAt": state.EndedAt, "log": state.Log, "result": state.Result, "error": state.Error}
}

func (h *Handler) cloudStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.Status.Run(ctx, watchsession.ConnectedWatch), nil
	})
}

func (h *Handler) cloudLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if !httpx.DecodeBody(w, r, &body) {
		return
	}

	if body.Email == "" || body.Password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "email and password required")
		return
	}

	res, err := h.Actions.Login.Run(r.Context(), strings.TrimSpace(body.Email), body.Password)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) cloudMFA(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}

	if !httpx.DecodeBody(w, r, &body) {
		return
	}

	if body.Code == "" {
		httpx.WriteError(w, http.StatusBadRequest, "code required")
		return
	}

	if err := h.Actions.VerifyCode.Run(r.Context(), body.Code); err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) cloudLogout(w http.ResponseWriter, _ *http.Request) {
	if err := h.Actions.Logout.Run(); err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) cloudSyncStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Upload   *bool `json:"upload"`
		Download *bool `json:"download"`
	}

	// An empty body means both directions; anything else must be valid JSON.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, httpx.MaxJSONBody))
	if err := dec.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	up := body.Upload == nil || *body.Upload
	down := body.Download == nil || *body.Download

	if _, err := h.Actions.StartSync.Run(r.Context(), connect.SyncOptions{Upload: up, Download: down}, nil); err != nil {
		httpx.WriteErr(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusAccepted, snapshot(h.Actions.SyncState.Run()))
}

func (h *Handler) cloudSyncState(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, snapshot(h.Actions.SyncState.Run()))
}

func (h *Handler) cloudMessages(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), h.Actions.Messages.Run)
}

func (h *Handler) cloudSettings(w http.ResponseWriter, r *http.Request) {
	httpx.WithAccount(w, r, h.Manager.Gate(), h.Actions.Settings.Run)
}

func (h *Handler) cloudSettingsPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Changes map[string]any `json:"changes"`
	}

	if !httpx.DecodeBody(w, r, &body) {
		return
	}

	if len(body.Changes) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "changes required")
		return
	}

	httpx.WithAccount(w, r, h.Manager.Gate(), func(ctx context.Context) (any, error) {
		return h.Actions.ApplySettings.Run(ctx, body.Changes)
	})
}
