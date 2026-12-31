package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	jsonAnswer    = "application/json; charset=utf-8"
	noWatchAnswer = "{\n \"connected\": false,\n \"error\": \"no Garmin watch found\"\n}\n"
)

func TestWatchAnswers(t *testing.T) {
	t.Parallel()

	missing := errors.New("no Garmin watch found")
	session := func(_ context.Context, sess *watchsession.Session) (any, error) { return sess != nil, nil }

	for _, tt := range []struct {
		name    string
		open    error
		answer  func(http.ResponseWriter, *http.Request, *watchsession.Manager, func(context.Context, *watchsession.Session) (any, error))
		body    func(context.Context, *watchsession.Session) (any, error)
		status  int
		want    string
		content string
	}{
		{name: "with the watch", answer: WithWatch, body: session, status: http.StatusOK, want: "true\n", content: jsonAnswer},
		{name: "no watch", open: missing, answer: WithWatch, body: session, status: http.StatusServiceUnavailable, want: noWatchAnswer, content: jsonAnswer},
		{name: "a watch is not needed", open: missing, answer: WithCurrentWatch, body: session, status: http.StatusOK, want: "false\n", content: jsonAnswer},
		{name: "file", answer: WithWatch, body: func(context.Context, *watchsession.Session) (any, error) {
			return Download{Name: "a.gpx", MediaType: "application/gpx+xml", Data: []byte("<gpx/>")}, nil
		}, status: http.StatusOK, want: "<gpx/>", content: "application/gpx+xml"},
		{name: "refused", answer: WithCurrentWatch, body: func(context.Context, *watchsession.Session) (any, error) {
			return nil, device.ErrInvalidArgument
		}, status: http.StatusBadRequest, want: "{\n \"error\": \"" + device.ErrInvalidArgument.Error() + "\"\n}\n", content: jsonAnswer},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
				if tt.open != nil {
					return nil, tt.open
				}

				return device.NewDirFS(root)
			})
			t.Cleanup(manager.Drop)

			w := httptest.NewRecorder()
			tt.answer(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/x", nil), manager, tt.body)

			if w.Code != tt.status || w.Body.String() != tt.want || w.Header().Get("Content-Type") != tt.content {
				t.Fatalf("status=%d type=%q body=%q", w.Code, w.Header().Get("Content-Type"), w.Body)
			}
		})
	}
}
