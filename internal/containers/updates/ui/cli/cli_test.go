package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type updatesReadDevice struct {
	device.Device
	appErr     error
	onAppsRead func()
}

func (d updatesReadDevice) Read(ctx context.Context, path string) ([]byte, error) {
	if path == watchsession.PathAppsConfig {
		if d.onAppsRead != nil {
			d.onAppsRead()
		}
		// root.3 -> config.2 -> list.3 -> App.name(3); native apps have no store lookup.
		return []byte("\x1a\x0c\x12\x0a\x1a\x08\x1a\x06native"), d.appErr
	}

	return d.Device.Read(ctx, path)
}

// service is Garmin's update service.
type service struct{ http.Handler }

func (s service) RoundTrip(req *http.Request) (*http.Response, error) {
	answer := httptest.NewRecorder()
	s.ServeHTTP(answer, req)

	return answer.Result(), nil
}

func TestUpdatesReportsPartialCheckFailures(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                   string
		softwareFail, appsFail bool
		cancelOnApps           bool
	}{
		{name: "success"},
		{name: "software failed", softwareFail: true},
		{name: "apps failed", appsFail: true},
		{name: "both failed", softwareFail: true, appsFail: true},
		{name: "cancelled", appsFail: true, cancelOnApps: true},
	} {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%t", tt.name, asJSON), func(t *testing.T) {
				t.Parallel()

				dev, err := device.NewDirFS(testdump.Root(t))
				if err != nil {
					t.Fatal(err)
				}

				var appErr error
				if tt.appsFail {
					appErr = errors.New("synthetic registry unavailable")
				}

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				readDevice := updatesReadDevice{Device: dev, appErr: appErr}
				if tt.cancelOnApps {
					readDevice.onAppsRead = cancel
				}

				manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return readDevice, nil })

				t.Cleanup(func() {
					if err := manager.Close(context.WithoutCancel(t.Context())); err != nil {
						t.Error(err)
					}
				})

				answer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if tt.softwareFail {
						w.WriteHeader(http.StatusBadGateway)
						return
					}

					_, _ = io.WriteString(w, `{"updates":[{"partNumber":"006-test","productName":"synthetic"}]}`)
				})

				var output bytes.Buffer

				commands := &Commands{Out: clix.NewPrinter(&output), JSON: asJSON, Manager: manager, Actions: updates.New(service{answer}, nil, manager, (apps.ReadRegistryAction{}).Run)}
				err = clix.Dispatch(ctx, "garminctl", Table(), commands, []string{"updates"}, clix.NewPrinter(io.Discard))

				wantExit := 0
				if tt.softwareFail || tt.appsFail {
					wantExit = 1
				}

				if tt.cancelOnApps {
					wantExit = 130
				}

				if clix.ExitCode(err) != wantExit {
					t.Fatalf("exit=%d, want %d; error=%v", clix.ExitCode(err), wantExit, err)
				}

				checkUpdatesOutput(t, &output, asJSON, tt.softwareFail, tt.appsFail)
			})
		}
	}
}

func checkUpdatesOutput(t *testing.T, output *bytes.Buffer, asJSON, softwareFail, appsFail bool) {
	t.Helper()

	if !asJSON {
		if !strings.Contains(output.String(), "Watch software (Garmin update service):") || !strings.Contains(output.String(), "Connect IQ apps:") {
			t.Fatalf("text sections changed: %s", output)
		}

		return
	}

	var result struct {
		Software []updates.SoftwareUpdate `json:"software"`
		Apps     []updates.AppUpdate      `json:"apps"`
		Errors   map[string]string        `json:"errors"`
	}
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	if !softwareFail && len(result.Software) != 1 {
		t.Fatalf("partial software result lost: %s", output)
	}

	if (result.Errors["software"] != "") != softwareFail || (result.Errors["apps"] != "") != appsFail {
		t.Fatalf("named errors changed: %s", output)
	}

	if !softwareFail && !appsFail && bytes.Contains(output.Bytes(), []byte(`"errors"`)) {
		t.Fatalf("successful JSON unexpectedly changed shape: %s", output)
	}
}

func TestUpdatesPerAppFailureAndOutputFailureRemainErrors(t *testing.T) {
	t.Parallel()

	app := updates.AppUpdate{App: apps.App{ID: "synthetic-app"}, Error: "synthetic store unavailable"}

	var output bytes.Buffer

	cli := &Commands{JSON: true, Out: clix.NewPrinter(&output)}
	if err := cli.reportUpdates(nil, nil, []updates.AppUpdate{app}, nil); clix.ExitCode(err) != 1 {
		t.Fatalf("per-app error ignored: %v", err)
	}

	if !strings.Contains(output.String(), app.Error) || !strings.Contains(output.String(), `"errors"`) {
		t.Fatalf("per-app failure was not retained: %s", &output)
	}

	backendErr := errors.New("synthetic update error")
	cli.Out = clix.NewPrinter(updateFailedWriter{})

	err := cli.reportUpdates(nil, backendErr, nil, nil)
	if !errors.Is(err, backendErr) || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("output failure hid check failure: %v", err)
	}
}

type updateFailedWriter struct{}

func (updateFailedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
