package testdump

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// WorkoutSpecJSON exercises normalization, repeat groups and target mapping.
const WorkoutSpecJSON = `{"name":" Fixture workout ","sport":" RUNNING ","description":"Synthetic only","steps":[{"duration":"10m","type":" WARMUP "},{"repeat":2,"steps":[{"distance":"400m","target":"pace 4:30-4:45"},{"duration":"90s","target":"hr zone 2"}]},{"calories":20,"target":"power 200-250"}]}`

// WorkoutPayload is an opaque, synthetic queued file; it never reaches USB.
const WorkoutPayload = "synthetic queued workout"

// WorkoutRoot adds the existing NewFiles directory used by local writes.
func WorkoutRoot(tb testing.TB) string {
	tb.Helper()

	root := Root(tb)
	if err := os.MkdirAll(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		tb.Fatal(err)
	}

	return root
}

// WorkoutClient supplies a synthetic saved account and rejects unlisted HTTP.
func WorkoutClient(tb testing.TB, mode string) *gc.Client {
	tb.Helper()
	return workoutClient(tb, filepath.Join(tb.TempDir(), "account.json"), mode)
}

func workoutClient(tb testing.TB, store, mode string) *gc.Client {
	tb.Helper()

	session := gc.Session{Email: "workout@example.invalid", OAuth1: &gc.OAuth1Token{Token: "synthetic"}, OAuth2: &gc.OAuth2Token{AccessToken: "synthetic", ExpiresAt: time.Now().Add(time.Hour).Unix()}}

	data, err := json.Marshal(session)
	if err != nil {
		tb.Fatal(err)
	}

	if err := os.WriteFile(store, data, 0o600); err != nil {
		tb.Fatal(err)
	}

	client := gc.New(store)
	if err := client.StoreError(); err != nil {
		tb.Fatal(err)
	}

	client.HTTP.Transport = &workoutTransport{mode: mode}

	return client
}

type workoutTransport struct {
	mode string

	mu     sync.Mutex
	writes []string
}

// record keeps a request that changes something, as "METHOD path body".
func (f *workoutTransport) record(req *http.Request) error {
	if req.Method == http.MethodGet {
		return nil
	}

	var body []byte

	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			return err
		}

		req.Body = io.NopCloser(bytes.NewReader(body))
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.writes = append(f.writes, strings.TrimSpace(req.Method+" "+req.URL.Path+" "+string(body)))

	return nil
}

// workoutDocument is one workout as Connect answers, with the owner and a few
// of the empty fields it repeats for every step.
const workoutDocument = `{"workoutId":42,"ownerId":1,"workoutName":"Fixture workout","description":"Two sets","updatedDate":"2000-01-02T12:00:00.0",` +
	`"sportType":{"sportTypeId":5,"sportTypeKey":"strength_training"},"estimatedDurationInSecs":123.6,"workoutProvider":null,"author":{"displayName":"owner","fullName":"Owner"},` +
	`"workoutSegments":[{"segmentOrder":1,"workoutSteps":[{"type":"RepeatGroupDTO","stepOrder":1,"stepType":{"stepTypeKey":"repeat"},"numberOfIterations":2,"workoutSteps":[` +
	`{"type":"ExecutableStepDTO","stepId":7,"stepOrder":2,"stepType":{"stepTypeKey":"interval"},"endCondition":{"conditionTypeKey":"reps"},"endConditionValue":10.0,"category":"SQUAT","exerciseName":"GOBLET_SQUAT","weightValue":16000.0,"description":"Slow down","targetType":null},` +
	`{"type":"ExecutableStepDTO","stepId":8,"stepOrder":3,"stepType":{"stepTypeKey":"rest"},"endCondition":{"conditionTypeKey":"fixed.rest"},"endConditionValue":60.0,"category":null,"exerciseName":null,"weightValue":-1.0,"targetType":{"workoutTargetTypeKey":"no.target"}}]}]}]}`

// fixedAnswers are the routes whose answer does not depend on the mode.
var fixedAnswers = map[string]string{
	"GET /workout-service/workout/42":                           workoutDocument,
	"DELETE /workout-service/workout/42":                        `{}`,
	"PUT /workout-service/workout/42":                           ``,
	"GET /calendar-service/year/2000/month/0":                   `{"calendarItems":[{"itemType":"workout","date":"2000-01-03","id":501,"workoutId":42,"title":"Fixture workout"},{"itemType":"activity","date":"2000-01-04","id":7001,"title":"Fixture run"}]}`,
	"POST /workout-service/schedule/42":                         `{"workoutScheduleId":9001,"calendarDate":"2000-01-05"}`,
	"GET /workout-service/schedule/9001":                        `{"workoutScheduleId":9001,"calendarDate":"2000-01-05","workout":{"workoutId":42,"workoutName":"Fixture workout"}}`,
	"PUT /workout-service/schedule/9001":                        ``,
	"DELETE /workout-service/schedule/9001":                     ``,
	"PUT /workout-service/schedule/sendtodevices":               ``,
	"GET /trainingplan-service/trainingplan/active-plans":       `{"trainingPlanList":[{"trainingPlanId":70,"name":"Fixture plan"}]}`,
	"POST /trainingplan-service/trainingplan/search":            `{"trainingPlanList":[{"trainingPlanId":7,"name":"Fixture catalogue plan"}]}`,
	"GET /trainingplan-service/trainingplan/tasks/70":           `{"taskList":[{"workoutId":42}]}`,
	"GET /trainingplan-service/trainingplan/schedule/7":         `{"trainingPlanId":70}`,
	"DELETE /trainingplan-service/trainingplan/trainingplan/70": ``,
}

func (f *workoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := f.record(req); err != nil {
		return nil, err
	}

	return f.answer(req)
}

func (f *workoutTransport) answer(req *http.Request) (*http.Response, error) {
	status, body := http.StatusOK, `{}`
	key := req.Method + " " + req.URL.Path

	if answer, ok := fixedAnswers[key]; ok {
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(answer)), Request: req}, nil
	}

	switch key {
	case "GET /workout-service/workout/44":
		status, body = http.StatusNotFound, `{"message":"HTTP 404 Not Found"}`
	case "GET /workout-service/workouts":
		body = `[{"workoutId":42,"workoutName":"Fixture workout","sportType":{"sportTypeKey":"running"},"estimatedDurationInSecs":123.6,"updateDate":"2000-01-02T12:00:00.0"},{"workoutId":43}]`
		if f.mode == "empty" {
			body = `[]`
		}
	case "POST /workout-service/workout":
		body = `{"workoutId":42,"estimatedDurationInSecs":123.6}`
		if f.mode == "zero" {
			body = `{"workoutId":0}`
		}
	case "POST /device-service/devicemessage/messages":
		if f.mode == "queue failure" {
			status, body = http.StatusConflict, `fixture queue rejected`
		} else if !queueMessagesNamed(req) {
			status, body = http.StatusBadRequest, `{"message":"Missing messageName","error":"BadRequestException"}` // as Garmin Connect answers
		}
	case "GET /device-service/devicemessage/messages":
		body = f.queue()
	case "GET /fixture-workout":
		body = WorkoutPayload
	case "PUT /device-service/devicemessage/message/41", "PUT /device-service/devicemessage/message/42":
		if req.URL.Query().Get("status") != "received" {
			return nil, fmt.Errorf("unexpected ack query: %s", req.URL)
		}

		if f.mode == "ack failure" {
			status, body = http.StatusConflict, `fixture ack rejected`
		}
	default:
		return nil, fmt.Errorf("unexpected workout fixture request: %s %s", req.Method, req.URL)
	}

	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// queue is what Garmin Connect has for the watch: a workout only after it was sent.
func (f *workoutTransport) queue() string {
	const settings = `{"messageId":99,"messageType":"settings-change","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/forbidden","messageName":"Leave queued"}}`

	f.mu.Lock()
	sent := slices.ContainsFunc(f.writes, func(w string) bool { return strings.HasPrefix(w, "POST /device-service/devicemessage/messages") })
	f.mu.Unlock()

	switch {
	case f.mode == ThreeWorkouts:
		return `{"messages":[` + queuedWorkout("41") + `,` + queuedWorkout("42") + `,` + queuedWorkout("43") + `]}`
	case sent:
		return `{"messages":[` + settings + `,{"messageId":42,"messageType":"workouts","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/fixture-workout","messageName":"Fixture workout"}}]}`
	default:
		return `{"messages":[` + settings + `]}`
	}
}

// ThreeWorkouts is the mode in which Garmin Connect has three workouts for the watch.
const ThreeWorkouts = "three workouts"

func queuedWorkout(id string) string {
	return `{"messageId":` + id + `,"messageType":"workouts","metaData":{"fileType":"FIT","messageUrl":"https://connectapi.garmin.com/fixture-workout","messageName":"Workout ` + id + `"}}`
}

// UnpluggedAfter returns dev, which goes away when it gets one file more than written.
func UnpluggedAfter(dev device.Device, written int) device.Device {
	return &unpluggedDevice{Device: dev, left: written}
}

type unpluggedDevice struct {
	device.Device

	left int
}

func (d *unpluggedDevice) Write(ctx context.Context, path string, data []byte) error {
	if d.left == 0 {
		return device.ErrDisconnected
	}

	d.left--

	return d.Device.Write(ctx, path, data)
}

// queueMessagesNamed reports whether every queued message carries a name.
func queueMessagesNamed(req *http.Request) bool {
	var messages []struct {
		Name string `json:"messageName"`
	}

	if req.Body == nil || json.NewDecoder(req.Body).Decode(&messages) != nil || len(messages) == 0 {
		return false
	}

	for _, m := range messages {
		if strings.TrimSpace(m.Name) == "" {
			return false
		}
	}

	return true
}

// WorkoutCLIEnvironment isolates CLI account paths and its default transport.
// Tests using this helper must not run in parallel. The returned function lists
// the requests that changed something, as "METHOD path body".
func WorkoutCLIEnvironment(t *testing.T, mode string) (writes func() []string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())

	store := gc.DefaultStorePath()
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}

	transport := &workoutTransport{mode: mode}
	workoutClient(t, store, mode)

	previous := http.DefaultTransport
	http.DefaultTransport = transport

	t.Cleanup(func() { http.DefaultTransport = previous })

	return func() []string {
		transport.mu.Lock()
		defer transport.mu.Unlock()

		return slices.Clone(transport.writes)
	}
}
