package contracts

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// answersWithoutWatch lists the API routes that do not reach for the watch when
// they get an empty request: they do not need it, or refuse the request first.
var answersWithoutWatch = map[string]bool{
	"DELETE /api/connect/activities/{id}":         true,
	"DELETE /api/gear/{id}/activities/{activity}": true,
	"DELETE /api/health/weight":                   true,
	"DELETE /api/navigation":                      true,
	"DELETE /api/updates/software":                true,
	"DELETE /api/workouts/{id}":                   true,
	"GET /api/cloud/status":                       true,
	"GET /api/cloud/sync":                         true,
	"GET /api/connect/activities":                 true,
	"GET /api/connect/activities/{id}":            true,
	"GET /api/gear":                               true,
	"GET /api/health/challenges":                  true,
	"GET /api/health/daily":                       true,
	"GET /api/health/day":                         true,
	"GET /api/health/extras":                      true,
	"GET /api/health/goals":                       true,
	"GET /api/health/weight":                      true,
	"GET /api/mcp":                                true,
	"GET /api/schema":                             true,
	"GET /api/server":                             true,
	"GET /api/settings/diff":                      true,
	"GET /api/settings/snapshots":                 true,
	"GET /api/status":                             true,
	"GET /api/store":                              true,
	"GET /api/store/apps/{id}":                    true,
	"GET /api/workouts":                           true,
	"POST /api/cloud/login":                       true,
	"POST /api/cloud/logout":                      true,
	"POST /api/cloud/sync":                        true,
	"POST /api/cloud/mfa":                         true,
	"POST /api/connect/import":                    true,
	"POST /api/disconnect":                        true,
	"POST /api/health/hydration":                  true,
	"POST /api/health/weight":                     true,
	"POST /api/updates/software/install":          true,
	"POST /api/workouts":                          true,
	"POST /api/workouts/preview":                  true,
	"PUT /api/cloud/settings":                     true,
	"PUT /api/connect/activities/{id}":            true,
	"PUT /api/connect/activities/{id}/sets":       true,
	"PUT /api/gear/{id}/activities/{activity}":    true,
}

// noWatch is the opener of a computer without a watch.
func noWatch(context.Context) (device.Device, error) { return nil, errNoWatch }

var errNoWatch = errors.New("no watch connected")

// The page and other clients tell a missing watch from a failure by this answer.
func TestEveryWatchRouteSaysThatThereIsNoWatch(t *testing.T) { //nolint:paralleltest // the server reads isolated process account paths.
	isolateContractAccount(t)
	testdump.HealthEnvironment(t)

	var opens atomic.Int32

	server := serveContractRoot(t, func(ctx context.Context) (device.Device, error) {
		opens.Add(1)
		return noWatch(ctx)
	})
	values := strings.NewReplacer("{name}", "fixture.fit", "{id}", "7", "{ref}", "app", "{activity}", "9")

	for _, route := range httpRoutes {
		method, path, _ := strings.Cut(route, " ")
		if !strings.HasPrefix(path, "/api/") {
			continue
		}

		opens.Store(0)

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

		refused := response.StatusCode == http.StatusServiceUnavailable && string(body) == "{\n \"connected\": false,\n \"error\": \"no watch connected\"\n}\n"
		if refused == answersWithoutWatch[route] || (opens.Load() > 0) == answersWithoutWatch[route] {
			t.Errorf("%s: opened %d times, %d %s", route, opens.Load(), response.StatusCode, body)
		}
	}
}
