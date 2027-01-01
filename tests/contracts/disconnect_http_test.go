package contracts

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestDisconnectHTTPLastsUntilTheWatchIsConnectedAgain(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	ts := serveContractRoot(t, contractHost(t), func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	files := func(status int) string {
		_, body := contractAnswer(t, ts, http.MethodGet, "/api/files?path=GARMIN", "", status)
		return string(body)
	}

	files(http.StatusOK)

	for _, connect := range []struct{ method, path string }{{http.MethodPost, "/api/connect"}, {http.MethodGet, "/api/status?connect=1"}} {
		contractAnswer(t, ts, http.MethodPost, "/api/disconnect", "", http.StatusOK)

		if body := files(http.StatusServiceUnavailable); !strings.Contains(body, "garminctl let go of it; choose Connect watch on its page") {
			t.Fatalf("after Disconnect: %s", body)
		}

		contractAnswer(t, ts, connect.method, connect.path, "", http.StatusOK)
		files(http.StatusOK)
	}
}
