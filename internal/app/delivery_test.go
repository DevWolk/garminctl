package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	deliveryMessagesPath = "/device-service/devicemessage/messages"
	deliveryProfilePath  = "/userprofile-service/socialProfile"
	ackFailureMode       = "ack failure"
)

type deliveryTransport func(*http.Request) (*http.Response, error)

func (f deliveryTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type deliveryWriteDevice struct {
	device.Device
	fail bool
}

func (d deliveryWriteDevice) Write(ctx context.Context, path string, data []byte) error {
	if d.fail {
		return errors.New("fixture write failed")
	}

	return d.Device.Write(ctx, path, data)
}

func TestHealthAccessNeedsNoWatchAndKeepsIdentityPerCaller(t *testing.T) {
	t.Parallel()

	runtime := NewRuntime(t.Context(), func(context.Context) (device.Device, error) {
		t.Error("the account asked for a watch")
		return nil, device.ErrDisconnected
	}, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	client := testdump.HealthClient(t, "")
	delegate := client.HTTP.Transport

	var profiles atomic.Int32

	client.HTTP.Transport = deliveryTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == deliveryProfilePath {
			profiles.Add(1)
		}

		return delegate.RoundTrip(req)
	})
	open := resolve[health.OpenAccount](t, testServices(t, runtime, client))

	access := open()
	if access.Client != client {
		t.Fatal("health access replaced the shared account")
	}

	for range 2 {
		if name, err := access.DisplayName(t.Context()); err != nil || name != "fixture-health" {
			t.Fatalf("identity=%q error=%v", name, err)
		}
	}

	if profiles.Load() != 1 {
		t.Fatalf("one caller fetched %d profiles", profiles.Load())
	}

	if _, err := open().DisplayName(t.Context()); err != nil || profiles.Load() != 2 {
		t.Fatalf("next caller reused the previous caller's profile: calls=%d error=%v", profiles.Load(), err)
	}
}

func TestWorkoutDeliveryUsesTheOpenWatchAndTheSharedAccount(t *testing.T) {
	t.Parallel()

	root := testdump.WorkoutRoot(t)

	var opens atomic.Int32

	runtime := NewRuntime(t.Context(), func(context.Context) (device.Device, error) {
		opens.Add(1)
		return device.NewDirFS(root)
	}, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
	defer cancel()

	epoch, err := runtime.Manager().Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var requests []string

	account := testdump.WorkoutClient(t, "")
	account.HTTP.Transport = deliveryTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.Method+" "+req.URL.Path)

		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
	})

	services := testServices(t, runtime, account)

	queue := resolve[workouts.DeliveryFor](t, services)(epoch)
	shared := resolve[workouts.Account](t, services)

	var out map[string]any
	if err := errors.Join(shared.GetJSON(ctx, "/get", &out), shared.SendJSON(ctx, http.MethodPut, "/json", out, nil), shared.PostForm(ctx, "/form", &out)); err != nil {
		t.Fatal(err)
	}

	if want := []string{"GET /get", "PUT /json", "POST /form"}; !slices.Equal(requests, want) {
		t.Fatalf("requests of the shared account=%q, want %q", requests, want)
	}

	if dx, err := queue.DeviceXML(ctx); err != nil || dx.UnitID == 0 {
		t.Fatalf("borrowed metadata=%+v error=%v", dx, err)
	}

	if opens.Load() != 1 {
		t.Fatalf("workout delivery reopened the watch: opens=%d", opens.Load())
	}
}

func TestWorkoutDeliveryQueuesAndWritesBeforeAck(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, mode string
		fail       bool
	}{
		{name: "delivered"},
		{name: "failed write", fail: true},
		{name: "failed ack", mode: ackFailureMode},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			checkWorkoutDelivery(t, test.mode, test.fail)
		})
	}
}

func checkWorkoutDelivery(t *testing.T, mode string, fail bool) {
	t.Helper()

	root := testdump.WorkoutRoot(t)
	client := testdump.WorkoutClient(t, mode)
	delegate := client.HTTP.Transport

	var (
		acks, queued, downloads, opens atomic.Int32
		runtime                        *process.Runtime
	)

	client.HTTP.Transport = deliveryTransport(func(req *http.Request) (*http.Response, error) {
		if runtime.Manager().Gate().Snapshot().Operations != 0 {
			t.Errorf("the watch is held during %s %s", req.Method, req.URL.Path)
		}

		if req.Method == http.MethodPost && req.URL.Path == deliveryMessagesPath {
			queued.Add(1)
			checkWorkoutQueueBody(t, req)
		}

		if req.URL.Path == "/fixture-workout" {
			downloads.Add(1)
		}

		if req.Method == http.MethodPut {
			acks.Add(1)
			checkDeliveredWorkout(t, root)
		}

		return delegate.RoundTrip(req)
	})
	runtime = NewRuntime(t.Context(), func(context.Context) (device.Device, error) {
		opens.Add(1)

		fs, err := device.NewDirFS(root)

		return deliveryWriteDevice{Device: fs, fail: fail}, err
	}, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	pulled, err := resolve[workouts.Actions](t, testServices(t, runtime, client)).Send.Run(t.Context(), 42, "Fixture workout")
	if err != nil || len(pulled) != 1 || pulled[0].MessageID != 42 || queued.Load() != 1 || downloads.Load() != 1 || opens.Load() != 1 {
		t.Fatalf("pulled=%+v error=%v queue=%d downloads=%d opens=%d", pulled, err, queued.Load(), downloads.Load(), opens.Load())
	}

	checkWorkoutDeliveryResult(t, pulled, int(acks.Load()), fail, mode)
}

func checkWorkoutDeliveryResult(t *testing.T, pulled []connect.PulledFile, acks int, fail bool, mode string) {
	t.Helper()

	if fail {
		if acks != 0 || pulled[0].Path != "" || !strings.Contains(pulled[0].Error, "fixture write failed") {
			t.Fatalf("failed write: acks=%d pulled=%+v", acks, pulled)
		}

		return
	}

	if acks != 1 || pulled[0].Bytes != len(testdump.WorkoutPayload) || (pulled[0].Error != "") != (mode == ackFailureMode) {
		t.Fatalf("delivery: acks=%d pulled=%+v", acks, pulled)
	}
}

// checkDeliveredWorkout runs inside the ack request, so it reports with
// Errorf instead of stopping the HTTP client's caller.
func checkDeliveredWorkout(t *testing.T, root string) {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(root, "GARMIN", "NewFiles", "*.FIT"))
	if err != nil || len(files) != 1 {
		t.Errorf("ack before single write: files=%v error=%v", files, err)
		return
	}

	data, err := os.ReadFile(files[0])
	if err != nil || string(data) != testdump.WorkoutPayload {
		t.Errorf("ack before complete write: data=%q error=%v", data, err)
	}
}

func checkWorkoutQueueBody(t *testing.T, req *http.Request) {
	t.Helper()

	data, err := io.ReadAll(req.Body)
	if err != nil {
		t.Errorf("queue payload: %v", err)
		return
	}

	req.Body = io.NopCloser(bytes.NewReader(data)) // the fixture reads it again

	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) != 1 {
		t.Errorf("queue payload=%v error=%v", rows, err)
		return
	}

	if id, ok := rows[0]["deviceId"].(float64); !ok || id <= 0 {
		t.Error("queue payload has no watch unit ID")
	}

	delete(rows[0], "deviceId")

	want := map[string]any{"messageUrl": "workout-service/workout/FIT/42", "messageType": "workouts", "groupName": nil, "messageName": "Fixture workout", "priority": float64(1), "fileType": "FIT", "metaDataId": float64(42)}
	if !reflect.DeepEqual(rows[0], want) {
		t.Errorf("queue payload=%v, want=%v", rows[0], want)
	}
}
