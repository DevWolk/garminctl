package contracts

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// The page offers the sign-in on this status, whatever the text says.
func TestEveryAccountRouteSaysThatNobodyIsSignedIn(t *testing.T) { //nolint:paralleltest // the server reads isolated process account paths.
	isolateContractAccount(t)

	root := testdump.ConnectRoot(t)
	ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

	for _, test := range []struct{ method, path, body string }{ //nolint:paralleltest // the server reads isolated process account paths.
		{method: http.MethodGet, path: "/api/health/daily"},
		{method: http.MethodGet, path: "/api/health/daily?days=30"},
		{method: http.MethodGet, path: "/api/health/day?date=2000-01-02"},
		{method: http.MethodGet, path: healthExtrasPath},
		{method: http.MethodGet, path: "/api/health/weight?date=2000-01-02"},
		{method: http.MethodPost, path: healthWeightPath, body: `{"kg":70}`},
		{method: http.MethodDelete, path: "/api/health/weight?date=2000-01-02&id=7"},
		{method: http.MethodPost, path: "/api/health/hydration", body: `{"ml":100}`},
		{method: http.MethodGet, path: "/api/health/goals"},
		{method: http.MethodGet, path: "/api/health/challenges"},
		{method: http.MethodGet, path: "/api/gear"},
		{method: http.MethodPut, path: "/api/gear/g1/activities/7"},
		{method: http.MethodDelete, path: "/api/gear/g1/activities/7"},
		{method: http.MethodGet, path: "/api/connect/activities"},
		{method: http.MethodGet, path: "/api/connect/activities/7"},
		{method: http.MethodPut, path: "/api/connect/activities/7", body: `{"name":"a"}`},
		{method: http.MethodPut, path: "/api/connect/activities/7/sets", body: `{"sets":[{"reps":5}]}`},
		{method: http.MethodDelete, path: "/api/connect/activities/7"},
		{method: http.MethodPost, path: "/api/connect/import?name=a.tcx", body: "<TrainingCenterDatabase/>"},
		{method: http.MethodGet, path: workoutsAPI},
		{method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `}`},
		{method: http.MethodPost, path: "/api/workouts/7/send"},
		{method: http.MethodDelete, path: "/api/workouts/7"},
		{method: http.MethodGet, path: "/api/cloud/messages"},
		{method: http.MethodGet, path: connectSettingsPath},
		{method: http.MethodPut, path: connectSettingsPath, body: connectLanguageChangeJSON},
		{method: http.MethodPost, path: "/api/cloud/sync"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			_, data := contractAnswer(t, ts, test.method, test.path, test.body, http.StatusUnauthorized)
			if !strings.Contains(string(data), "not signed in to Garmin Connect") {
				t.Errorf("answer=%s", data)
			}
		})
	}
}
