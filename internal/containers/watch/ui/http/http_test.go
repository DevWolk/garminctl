package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func testFileHandler(t *testing.T) (*watchsession.Manager, *http.ServeMux) {
	t.Helper()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return nil, errors.New("synthetic missing watch") })

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), testdump.Patience)
		defer cancel()

		if err := manager.Close(ctx); err != nil {
			t.Error(err)
		}
	})

	mux := http.NewServeMux()
	(&Handler{Manager: manager}).RegisterRoutes(mux)

	return manager, mux
}

type unreadFileBody struct{ read bool }

func (b *unreadFileBody) Read([]byte) (int, error) { b.read = true; return 0, io.EOF }
func (*unreadFileBody) Close() error               { return nil }

func TestAStoppingServerRefusesAFileBeforeReadingIt(t *testing.T) {
	t.Parallel()

	manager, mux := testFileHandler(t)
	manager.Gate().Stop()

	body := new(unreadFileBody)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/file?path=any", body))

	if w.Code != http.StatusServiceUnavailable || body.read {
		t.Fatalf("status=%d body read=%v", w.Code, body.read)
	}
}
