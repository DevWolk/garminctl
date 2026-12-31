package contracts

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const workoutsAPI = "/api/workouts"

func TestWorkoutsHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process account paths and transports.
	for _, test := range []struct { //nolint:paralleltest // cases isolate process account paths and transports.
		name, method, path, body, mode string
		watch                          bool // the others need none
		status                         int
		normalize                      bool
		hash                           string
	}{
		{name: "workouts list", method: http.MethodGet, path: workoutsAPI, status: 200, hash: "5757e648bb2b44529889d8e3b240b9487db83d3f572ee0bd308a57b9c7118b82"},
		{name: "empty workouts", method: http.MethodGet, path: workoutsAPI, mode: emptyFixtureMode, status: 200, hash: "37517e5f3dc66819f61f5a7bb8ace1921282415f10551d2defa5c3eb0985b570"},
		{name: "preview", method: http.MethodPost, path: "/api/workouts/preview", body: `{"spec":` + testdump.WorkoutSpecJSON + `}`, status: 200, hash: "d292bc31d993f92b56f002da876b19c3f32ed263644ea14022095d1062f5d288"},
		{name: "invalid preview", method: http.MethodPost, path: "/api/workouts/preview", body: `{"spec":{}}`, status: 400, hash: "af00d8cc85b9a2bc18b49de20d31d98d3dc37d9bdb9f6ad6c511d1656c32d937"},
		{name: "trailing JSON", method: http.MethodPost, path: "/api/workouts/preview", body: `{} {}`, status: 400, hash: contractTrailingJSONHash},
		{name: "create", method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `}`, status: 200, hash: "955d52395dbd444594f65e836e450971f7c39b376bffd5b2da983c793aeb3aa5"},
		{name: "local overrides send", method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `,"local":true,"send":true}`, watch: true, status: 200, normalize: true, hash: "6e58a7d67ad6b2f01a66568d3fa03a61d4b745bf3b1426c39cc6876347aa97ac"},
		{name: "create and send", method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `,"send":true}`, watch: true, status: 200, normalize: true, hash: "1b284606ba23e308576a3d5a65e9d4cf3c7a157fdd208b652cdc1c282b0b4dca"},
		{name: "partial create", method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `,"send":true}`, mode: contractQueueFailure, watch: true, status: 200, hash: "79f0c297719aa39a9036d37f3771691f1a860bbdcc8993558bcb2b1ae8262c14"},
		{name: "zero id", method: http.MethodPost, path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `}`, mode: "zero", status: 500, hash: "51968c6d7d517eb5fa375f67718ceb9d7c88a130dfd35de133e1959fe236b8f5"},
		{name: "send", method: http.MethodPost, path: "/api/workouts/42/send?name=Fixture", watch: true, status: 200, normalize: true, hash: "67242eaaa0f655d15a9f79121c66502ed41e744926040bf297a9c631513e506f"},
		{name: "ack failure", method: http.MethodPost, path: "/api/workouts/42/send", mode: ackFailureMode, watch: true, status: 200, normalize: true, hash: "a327dcc1dc2288693297dee62d46e05a8309cb83fad914aecaa397cbe5c67cd4"},
		{name: "send failure", method: http.MethodPost, path: "/api/workouts/42/send", mode: contractQueueFailure, watch: true, status: 500, hash: "ca76c7c42120061cbcdd4ed9090547982474c2efca355061cf8822c5fcf748c0"},
		{name: "bad send id", method: http.MethodPost, path: "/api/workouts/no/send", status: 400, hash: "9ed27c99b693f4627830cb243ccb7b1d1ee42d2fb1f1c2fe17bb02032e1e75ba"},
		{name: "delete workout", method: http.MethodDelete, path: "/api/workouts/42", status: 200, hash: ""},
		{name: "bad delete id", method: http.MethodDelete, path: "/api/workouts/no", status: 400, hash: "9ed27c99b693f4627830cb243ccb7b1d1ee42d2fb1f1c2fe17bb02032e1e75ba"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.WorkoutCLIEnvironment(t, test.mode)

			open := noWatch

			if test.watch {
				root := testdump.WorkoutRoot(t)
				open = func(context.Context) (device.Device, error) { return device.NewDirFS(root) }
			}

			_, data := contractAnswer(t, serveContractRoot(t, open), test.method, test.path, test.body, test.status)

			if test.normalize {
				data = testdump.NormalizePendingPath(t, data)
			}

			if test.name == "delete workout" {
				if string(data) != "{\n \"ok\": true\n}\n" {
					t.Fatalf("delete response=%s", data)
				}

				return
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

// What was to go to the watch is not saved in Garmin Connect either: the person
// connects the watch and sends the same request again.
func TestNothingIsSavedForAWatchThatIsNotThere(t *testing.T) { //nolint:paralleltest // cases isolate process account paths and transports.
	for name, test := range map[string]struct{ path, body string }{ //nolint:paralleltest // cases isolate process account paths and transports.
		"create and send": {path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `,"send":true}`},
		"only the watch":  {path: workoutsAPI, body: `{"spec":` + testdump.WorkoutSpecJSON + `,"local":true}`},
		"send":            {path: "/api/workouts/42/send"},
	} {
		t.Run(name, func(t *testing.T) {
			writes := testdump.WorkoutCLIEnvironment(t, "")

			_, data := contractAnswer(t, serveContractRoot(t, noWatch), http.MethodPost, test.path, test.body, http.StatusServiceUnavailable)
			if !strings.Contains(string(data), errNoWatch.Error()) || len(writes()) != 0 {
				t.Fatalf("answer=%s, sent to Garmin Connect: %q", data, writes())
			}
		})
	}
}

// The first of three queued workouts is on the watch when it is unplugged. The answer
// names it, and why the others are not there.
func TestAnUnplugDoesNotHideWhatWasWritten(t *testing.T) { //nolint:paralleltest // isolates the account path and process HTTP transport
	testdump.WorkoutCLIEnvironment(t, testdump.ThreeWorkouts)

	root := testdump.WorkoutRoot(t)
	open := func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		return testdump.UnpluggedAfter(dev, 1), err
	}

	type delivery struct {
		Pulled          []connect.PulledFile
		Note, SendError string
	}

	route := func(path, body string) (d delivery) {
		_, data := contractAnswer(t, serveContractRoot(t, open), http.MethodPost, path, body, http.StatusOK)
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}

		return d
	}
	tool := func(name string, args map[string]any) (d delivery) {
		callSettingsTool(t, newMCPContractClientWithOpener(t, open), name, args, &d)

		return d
	}

	for name, d := range map[string]delivery{
		"POST /api/workouts":         route(workoutsAPI, `{"spec":`+testdump.WorkoutSpecJSON+`,"send":true}`),
		"POST /api/workouts/42/send": route("/api/workouts/42/send", ""),
		workoutCreateTool:            tool(workoutCreateTool, map[string]any{specArg: json.RawMessage(testdump.WorkoutSpecJSON)}),
		workoutSendTool:              tool(workoutSendTool, map[string]any{"id": 42}),
	} {
		if len(d.Pulled) != 2 || d.Pulled[0].Path == "" || d.Pulled[0].Error != "" || d.Pulled[1].Error == "" {
			t.Errorf("%s: pulled=%+v", name, d.Pulled)
		}

		if want := "the workout is queued for the watch, but the delivery ended early: watch disconnected"; !strings.Contains(d.Note+d.SendError, want) {
			t.Errorf("%s: note %q, sendError %q", name, d.Note, d.SendError)
		}
	}
}
