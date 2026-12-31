package httpx

import (
	"context"
	"fmt"
	"net/http"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// RouteRegistrar mounts feature API handlers before the shell applies guards.
type RouteRegistrar interface {
	RegisterRoutes(*http.ServeMux)
}

// Download is an answer that the browser saves as a file instead of reading it.
type Download struct {
	Name      string
	MediaType string
	Data      []byte
}

func writeDownload(w http.ResponseWriter, file Download) {
	w.Header().Set("Content-Type", file.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file.Name))
	_, _ = w.Write(file.Data)
}

// writeNoWatch answers that there is no watch to work with.
func writeNoWatch(w http.ResponseWriter, err error) {
	WriteJSON(w, ErrorStatus(err, http.StatusServiceUnavailable), struct {
		Connected bool   `json:"connected"`
		Error     string `json:"error,omitempty"`
	}{Error: err.Error()})
}

// WithWatch answers with what body returns while the watch is lent to it: a
// Download as a file, anything else as JSON. An error goes through WriteErr.
func WithWatch(w http.ResponseWriter, r *http.Request, watch *watchsession.Manager, body func(context.Context, *watchsession.Session) (any, error)) {
	value, err := watch.Use(r.Context(), body)
	writeResult(w, value, err)
}

// WithCurrentWatch is WithWatch for an answer that the watch only adds to: body
// gets no session when no watch is open.
func WithCurrentWatch(w http.ResponseWriter, r *http.Request, watch *watchsession.Manager, body func(context.Context, *watchsession.Session) (any, error)) {
	value, err := watch.UseCurrent(r.Context(), body)
	writeResult(w, value, err)
}

func writeResult(w http.ResponseWriter, value any, err error) {
	if err != nil {
		WriteErr(w, err)
		return
	}

	if file, ok := value.(Download); ok {
		writeDownload(w, file)
		return
	}

	WriteJSON(w, http.StatusOK, value)
}

// Admit reserves a mutating request before body or account-store work, without
// opening a watch or serializing network work through a watch lease.
func Admit(gate *lifecycle.Gate, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		release, err := gate.Enter(r.Context())
		if err != nil {
			WriteErr(w, err)
			return
		}
		defer release()

		next(w, r)
	}
}
