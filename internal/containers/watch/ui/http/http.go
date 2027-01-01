// Package http adapts watch file operations and FIT decoding to the local API.
package http

import (
	"context"
	"net/http"
	"path"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Handler uses the existing Manager; the shell applies origin guards and logging.
type Handler struct {
	Manager *watchsession.Manager
	Actions watch.Actions
}

// RegisterRoutes retains the existing file and decode paths.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files", h.files)
	mux.HandleFunc("GET /api/files/pending", h.pending)
	mux.HandleFunc("GET /api/file", h.fileGet)
	mux.HandleFunc("POST /api/file", httpx.Admit(h.Manager.Gate(), h.filePut))
	mux.HandleFunc("DELETE /api/file", httpx.Admit(h.Manager.Gate(), h.fileDelete))
	mux.HandleFunc("GET /api/decode", h.decode)
}

func (h *Handler) files(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.ListFiles.Run(ctx, sess, r.URL.Query().Get("path"))
	})
}

func (h *Handler) pending(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.PendingFiles.Run(ctx, sess)
	})
}

func (h *Handler) fileGet(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		p := r.URL.Query().Get("path")

		data, err := h.Actions.ReadFile.Run(ctx, sess, p)
		if err != nil {
			return nil, err
		}

		return httpx.Download{Name: path.Base(p), MediaType: "application/octet-stream", Data: data}, nil
	})
}

func (h *Handler) filePut(w http.ResponseWriter, r *http.Request) {
	data, ok := httpx.ReadBody(w, r, httpx.MaxUploadBytes)
	if !ok {
		return
	}

	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		p := r.URL.Query().Get("path")
		if err := h.Actions.WriteFile.Run(ctx, sess, p, data); err != nil {
			return nil, err
		}

		return map[string]any{"ok": true, "path": p, "bytes": len(data)}, nil
	})
}

func (h *Handler) fileDelete(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		p := r.URL.Query().Get("path")
		if err := h.Actions.DeleteFile.Run(ctx, sess, p); err != nil {
			return nil, err
		}

		return map[string]any{"ok": true}, nil
	})
}

func (h *Handler) decode(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, h.Manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return h.Actions.Decode.Run(ctx, sess, r.URL.Query().Get("path"))
	})
}
