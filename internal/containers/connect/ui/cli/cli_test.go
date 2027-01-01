package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestVerificationPromptCancellation(t *testing.T) {
	t.Parallel()

	input, output := io.Pipe()

	t.Cleanup(func() { _ = output.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := readVerificationCode(ctx, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled prompt = %v", err)
	}

	if _, err := output.Write([]byte("not required to unblock cancellation\n")); err == nil {
		t.Fatal("cancelled prompt retained its input reader")
	}
}

// stuckInput is a terminal-like input whose Close does not end a pending read.
type stuckInput struct{ release chan struct{} }

func (s stuckInput) Read([]byte) (int, error) {
	<-s.release

	return 0, io.EOF
}

func (stuckInput) Close() error { return nil }

func TestVerificationPromptCancellationDoesNotWaitForInput(t *testing.T) {
	t.Parallel()

	input := stuckInput{release: make(chan struct{})}

	t.Cleanup(func() { close(input.release) })

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	done := make(chan error, 1)

	go func() {
		_, err := readVerificationCode(ctx, input)
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled prompt = %v", err)
		}
	case <-time.After(testdump.Patience):
		t.Fatal("cancelled prompt waited for a line of input")
	}
}

func TestVerificationPromptEOF(t *testing.T) {
	t.Parallel()

	code, err := readVerificationCode(t.Context(), io.NopCloser(strings.NewReader("")))
	if err != nil || code != "" {
		t.Fatalf("EOF = %q, %v", code, err)
	}
}

// dispatch runs one cloud command.
func dispatch(t *testing.T, c *Commands, args ...string) error {
	t.Helper()

	return clix.Dispatch(t.Context(), "garminctl", Table(), c, append([]string{"cloud"}, args...), clix.NewPrinter(io.Discard))
}

func TestLogoutDeletesTheSavedSessionBeforeItSaysSo(t *testing.T) {
	t.Parallel()

	saved := filepath.Join(t.TempDir(), "garmin-connect.json")
	if err := os.WriteFile(saved, []byte(`{"email":"reader@example.invalid"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	stuck := t.TempDir() // a folder with content cannot be deleted like a file
	if err := os.WriteFile(filepath.Join(stuck, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for store, want := range map[string]string{saved: "signed out\n", stuck: ""} {
		var out bytes.Buffer

		account := gc.New(store)
		commands := &Commands{Out: clix.NewPrinter(&out), Actions: connect.New(func() *gc.Client { return account }, nil, nil, nil)}

		if err := dispatch(t, commands, "logout"); (err == nil) != (want != "") || out.String() != want {
			t.Errorf("logout = %v, output %q", err, &out)
		}
	}

	if _, err := os.Stat(saved); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the session is still there: %v", err)
	}
}

// syncCommands sync a fixture watch with a Connect that behaves as mode says.
func syncCommands(t *testing.T, mode string, asJSON bool) (*Commands, *bytes.Buffer) {
	t.Helper()

	root := testdump.ConnectRoot(t)
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	jobs := connect.NewSyncCoordinator(t.Context(), manager.Gate())

	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		if err := errors.Join(jobs.Close(ctx), manager.Close(ctx)); err != nil {
			t.Error(err)
		}
	})

	account, cache := testdump.ConnectClient(t, mode), t.TempDir()
	cloudFor := func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
		return connect.NewCloud(manager, epoch, account, connect.Config{CacheDir: cache, Deliveries: connect.NewDeliveries()})
	}
	out := new(bytes.Buffer)

	return &Commands{
		Out: clix.NewPrinter(out), JSON: asJSON, Manager: manager,
		Actions: connect.New(func() *gc.Client { return account }, manager, cloudFor, jobs),
	}, out
}

func TestCloudSyncFailsWhenSomethingWasNotSynced(t *testing.T) {
	t.Parallel()

	const uploadedOne = "uploaded 1"

	for _, tt := range []struct {
		name, mode string
		args       []string
		want       []string
		fails      bool
	}{
		{name: "complete", want: []string{uploadedOne, "pulled 1 item(s)"}},
		{name: "upload only", args: []string{"-no-download"}, want: []string{uploadedOne, "pulled 0 item(s)"}},
		{name: "download only", args: []string{"-no-upload"}, want: []string{"pulled 1 item(s)"}},
		{name: "failed upload", mode: "upload failure", want: []string{"uploaded 0", "pulled 1 item(s)"}, fails: true},
		{name: "failed delivery", mode: "download failure", want: []string{uploadedOne, "pulled 0 item(s)"}, fails: true},
		{name: "queue unavailable", mode: "queue failure", want: []string{uploadedOne, "pulled 0 item(s)"}, fails: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args := append([]string{"sync"}, tt.args...)

			commands, out := syncCommands(t, tt.mode, false)
			if err := dispatch(t, commands, args...); (err != nil) != tt.fails {
				t.Fatalf("error=%v", err)
			}

			for _, want := range tt.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output %q lacks %q", out, want)
				}
			}

			commands, out = syncCommands(t, tt.mode, true)
			if err := dispatch(t, commands, args...); (err != nil) != tt.fails || !strings.Contains(out.String(), `"pulled"`) {
				t.Fatalf("JSON output %q error=%v", out, err)
			}
		})
	}
}
