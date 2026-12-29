package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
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
	case <-time.After(5 * time.Second):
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

func TestLogoutCommandDeletesSessionCopiesBeforeReportingSuccess(t *testing.T) {
	t.Parallel()

	for _, failure := range []error{nil, errors.New("fixture backup is read-only")} {
		var out bytes.Buffer

		calls := 0
		account := gc.New(filepath.Join(t.TempDir(), "garmin-connect.json"))
		actions := connect.New(func() *gc.Client { return account }, nil, nil, nil, func(context.Context) error {
			calls++

			return failure
		})
		command := &Command{Out: clix.NewPrinter(&out), ErrOut: clix.NewPrinter(io.Discard), Actions: actions}

		err := command.Account(t.Context(), []string{"logout"})
		if !errors.Is(err, failure) || calls != 1 || (failure == nil) != strings.Contains(out.String(), "signed out") {
			t.Fatalf("failure=%v: error=%v calls=%d out=%q", failure, err, calls, &out)
		}
	}
}

// syncCommand runs syncs of a fixture watch against a Connect that behaves as
// mode says.
func syncCommand(t *testing.T, mode string, asJSON bool) (command *Command, epoch watchsession.ConnectionEpoch, out *bytes.Buffer) {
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

	lease, err := manager.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	epoch = lease.Epoch()
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}

	account, cache := testdump.ConnectClient(t, mode), t.TempDir()
	jobFor := func(epoch watchsession.ConnectionEpoch) *connect.Cloud {
		return connect.NewJobCloud(manager, epoch, account, connect.Config{CacheDir: cache})
	}
	out = new(bytes.Buffer)

	return &Command{
		Out: clix.NewPrinter(out), ErrOut: clix.NewPrinter(io.Discard), JSON: asJSON,
		Actions: connect.New(func() *gc.Client { return account }, nil, jobFor, jobs, nil),
	}, epoch, out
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

			command, epoch, out := syncCommand(t, tt.mode, false)
			if err := command.Sync(t.Context(), epoch, tt.args); (err != nil) != tt.fails {
				t.Fatalf("error=%v", err)
			}

			for _, want := range tt.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output %q lacks %q", out, want)
				}
			}

			command, epoch, out = syncCommand(t, tt.mode, true)
			if err := command.Sync(t.Context(), epoch, tt.args); (err != nil) != tt.fails || !strings.Contains(out.String(), `"pulled"`) {
				t.Fatalf("JSON output %q error=%v", out, err)
			}
		})
	}
}
