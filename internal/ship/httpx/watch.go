package httpx

import (
	"context"
	"mime"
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
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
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
func WithWatch[T any](w http.ResponseWriter, r *http.Request, watch *watchsession.Manager, body func(context.Context, *watchsession.Session) (T, error)) {
	value, err := watch.Use(r.Context(), body)
	writeResult(w, value, err)
}

// WithAccount is WithWatch for a body that is lent no watch: it asks Garmin, or borrows
// the watch itself for a part of its work. It is a job of the process, so a shutdown
// waits for it, and it works with no watch connected.
func WithAccount[T any](w http.ResponseWriter, r *http.Request, gate *lifecycle.Gate, body func(context.Context) (T, error)) {
	Admit(gate, func(w http.ResponseWriter, r *http.Request) {
		value, err := body(r.Context())
		writeResult(w, value, err)
	})(w, r)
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
		release, err := gate.EnterJob(r.Context())
		if err != nil {
			WriteErr(w, err)
			return
		}
		defer release()

		next(w, r)
	}
}
