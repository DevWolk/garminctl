package contracts

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// answersWithoutWatch lists the API routes that do not reach for the watch when
// they get an empty request: they do not need it, or refuse the request first.
var answersWithoutWatch = map[string]bool{
	"DELETE /api/health/weight":          true,
	"DELETE /api/navigation":             true,
	"DELETE /api/updates/software":       true,
	"GET /api/cloud/status":              true,
	"GET /api/cloud/sync":                true,
	"GET /api/mcp":                       true,
	"GET /api/server":                    true,
	"GET /api/settings/snapshots":        true,
	"GET /api/status":                    true,
	"GET /api/store":                     true,
	"GET /api/store/apps/{id}":           true,
	"POST /api/cloud/login":              true,
	"POST /api/cloud/logout":             true,
	"POST /api/cloud/mfa":                true,
	"POST /api/disconnect":               true,
	"POST /api/updates/software/install": true,
	"POST /api/workouts/preview":         true,
	"PUT /api/cloud/settings":            true,
}

// The page and other clients tell a missing watch from a failure by this answer.
func TestEveryWatchRouteSaysThatThereIsNoWatch(t *testing.T) { //nolint:paralleltest // the server reads isolated process account paths.
	isolateContractAccount(t)
	testdump.HealthEnvironment(t)

	server := serveContractRoot(t, func(context.Context) (device.Device, error) { return nil, errors.New("synthetic missing watch") })
	values := strings.NewReplacer("{name}", "fixture.fit", "{id}", "7", "{ref}", "app", "{activity}", "9")

	for _, route := range httpRoutes {
		method, path, _ := strings.Cut(route, " ")
		if !strings.HasPrefix(path, "/api/") || answersWithoutWatch[route] {
			continue
		}

		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+values.Replace(path), strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}

		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(response.Body)
		if err := errors.Join(err, response.Body.Close()); err != nil {
			t.Fatal(err)
		}

		if response.StatusCode != http.StatusServiceUnavailable || string(body) != "{\n \"connected\": false,\n \"error\": \"synthetic missing watch\"\n}\n" {
			t.Errorf("%s: %d %s", route, response.StatusCode, body)
		}
	}
}
