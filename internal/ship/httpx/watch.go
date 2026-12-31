package httpx

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// RouteRegistrar mounts feature API handlers before the shell applies guards.
type RouteRegistrar interface {
	RegisterRoutes(*http.ServeMux)
}

// WatchLease is the lifetime contract of a watch lease.
type WatchLease interface {
	Context() context.Context
	Epoch() watchsession.ConnectionEpoch
	Release() error
}

// WatchOwner admits operation groups and retires a matching broken connection.
type WatchOwner[L WatchLease] interface {
	Acquire(context.Context) (L, error)
	DropAt(watchsession.ConnectionEpoch) error
}

// CurrentWatchOwner borrows an already open watch or admits watch-free work.
type CurrentWatchOwner[L interface {
	WatchLease
	comparable
}] interface {
	AcquireCurrent(context.Context) (L, error)
	DropAt(watchsession.ConnectionEpoch) error
	Gate() *lifecycle.Gate
}

// WithCurrentWatch never opens a watch. A zero lease means no current Session;
// body still holds an admission permit and must not retain or release its lease.
func WithCurrentWatch[L interface {
	WatchLease
	comparable
}](ctx context.Context, owner CurrentWatchOwner[L], body func(context.Context, L) (any, error)) (any, error) {
	lease, err := owner.AcquireCurrent(ctx)
	if err != nil {
		return nil, err
	}

	var empty L
	if lease == empty {
		release, err := owner.Gate().Enter(ctx)
		if err != nil {
			return nil, err
		}
		defer release()

		return body(ctx, empty)
	}

	out, err := body(lease.Context(), lease)
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, owner.DropAt(lease.Epoch()))
	}

	return out, errors.Join(err, lease.Release())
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

// WriteNoWatch answers that there is no watch to work with.
func WriteNoWatch(w http.ResponseWriter, err error) {
	WriteJSON(w, ErrorStatus(err, http.StatusServiceUnavailable), struct {
		Connected bool   `json:"connected"`
		Error     string `json:"error,omitempty"`
	}{Error: err.Error()})
}

// WithWatch scopes a response to one watch lease: what body returns becomes the
// JSON answer, a Download becomes a file. An error of opening the watch goes
// through WriteNoWatch, one of body or of the release through WriteErr.
// body must use its supplied context and must not retain or release the lease.
func WithWatch[L WatchLease](w http.ResponseWriter, r *http.Request, owner WatchOwner[L], body func(context.Context, L) (any, error)) {
	lease, err := owner.Acquire(r.Context())
	if err != nil {
		WriteNoWatch(w, err)
		return
	}

	value, err := body(lease.Context(), lease)
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, owner.DropAt(lease.Epoch()))
	}

	err = errors.Join(err, lease.Release())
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
