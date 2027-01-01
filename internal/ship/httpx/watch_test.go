package httpx

import (
	"context"
	"errors"
	"maps"
	"mime"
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
		{name: "file", answer: WithWatch, body: func(context.Context, *watchsession.Session) (any, error) {
			return Download{Name: "a.gpx", MediaType: "application/gpx+xml", Data: []byte("<gpx/>")}, nil
		}, status: http.StatusOK, want: "<gpx/>", content: "application/gpx+xml"},
		{name: "refused", answer: WithWatch, body: func(context.Context, *watchsession.Session) (any, error) {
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

func TestDownloadKeepsTheName(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"2000-01-02.fit",
		`a "b" \c.mp3`,
		"Пісня №1.mp3",
		"no\u00a0break.mp3",
		"soft\u00adhyphen.mp3",
		"\U0001f469\u200d\U0001f680.gpx", // an emoji of two that a joiner holds together
	} {
		w := httptest.NewRecorder()
		writeDownload(w, Download{Name: name, MediaType: "application/octet-stream"})

		header := w.Header().Get("Content-Disposition")

		kind, params, err := mime.ParseMediaType(header)
		if err != nil || kind != "attachment" || !maps.Equal(params, map[string]string{"filename": name}) {
			t.Errorf("%q arrives as %s %q, %v: %s", name, kind, params, err, header)
		}
	}
}

// The account needs no watch, but a server that stops waits for its work.
func TestAccountAnswers(t *testing.T) {
	t.Parallel()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
		t.Error("the watch was opened")
		return nil, device.ErrDisconnected
	})
	gate := manager.Gate()

	answer := func(body func(context.Context) (any, error)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		WithAccount(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/x", nil), gate, body)

		return w
	}

	admitted := func(context.Context) (any, error) { return gate.Snapshot().Jobs, nil }
	if w := answer(admitted); w.Code != http.StatusOK || w.Body.String() != "1\n" || gate.Snapshot().Jobs != 0 {
		t.Errorf("status=%d body=%q, admitted after it: %d", w.Code, w.Body, gate.Snapshot().Jobs)
	}

	refused := func(context.Context) (any, error) { return nil, device.ErrInvalidArgument }
	if w := answer(refused); w.Code != http.StatusBadRequest {
		t.Errorf("refused: status=%d body=%q", w.Code, w.Body)
	}

	gate.Stop()

	late := func(context.Context) (any, error) { return nil, errors.New("the work started") }
	if w := answer(late); w.Code != http.StatusServiceUnavailable {
		t.Errorf("stopping: status=%d body=%q", w.Code, w.Body)
	}
}
