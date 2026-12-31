package connect

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func testCoordinator(t *testing.T, gate *lifecycle.Gate) *SyncCoordinator {
	t.Helper()

	coordinator := NewSyncCoordinator(t.Context(), gate)
	t.Cleanup(func() { _ = coordinator.Close(context.WithoutCancel(t.Context())) })

	return coordinator
}

func TestAutoSyncHasNothingToDoWhenSignedOut(t *testing.T) {
	t.Parallel()

	signedOut := gc.New(filepath.Join(t.TempDir(), "missing.json"))
	action := AutoSyncAction{account: func() *gc.Client { return signedOut }, sync: SyncSubAction{
		jobs: testCoordinator(t, new(lifecycle.Gate)),
		jobFor: func(watchsession.ConnectionEpoch) *Cloud {
			t.Error("signed-out plug-in started a sync")

			return nil
		},
	}}

	if notes, ok := action.Run(t.Context(), 3); !ok || notes != nil {
		t.Fatalf("notes=%q ok=%t", notes, ok)
	}
}

func TestAutoSyncUploadsAndDownloadsOnTheConnectionOfTheWatch(t *testing.T) {
	t.Parallel()

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), nil)
	c.gc = testdump.ConnectClient(t, "")
	action := AutoSyncAction{account: func() *gc.Client { return c.gc }, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}

	notes, ok := action.Run(t.Context(), epoch)
	if want := []string{"1 file(s) uploaded to Garmin Connect", "1 item(s) from Connect written to the watch"}; !ok || !slices.Equal(notes, want) {
		t.Fatalf("notes=%q ok=%t", notes, ok)
	}
}

func TestSyncNotesDescribeTheOutcome(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		state SyncSnapshot
		want  []string
	}{
		{
			name: "work done", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{Uploaded: 2}, Pulled: []PulledFile{{Path: "GARMIN/NewFiles/A.FIT"}}, Errors: []string{"one"}}},
			want: []string{"2 file(s) uploaded to Garmin Connect", "1 item(s) from Connect written to the watch", "1 sync error(s)"},
		},
		{
			name: "failed transfers", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{Failed: 1}, Pulled: []PulledFile{{Error: "watch full"}, {Error: "watch full"}}}},
			want: []string{"1 upload(s) failed", "2 item(s) from Connect failed: watch full"},
		},
		{name: "nothing new", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{}}}},
		{name: "failed", state: SyncSnapshot{Error: "synthetic failure"}, want: []string{"sync failed: synthetic failure"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if notes := syncNotes(tt.state); !slices.Equal(notes, tt.want) {
				t.Fatalf("notes=%q, want %q", notes, tt.want)
			}
		})
	}
}

func TestAutoSyncReportsAStartFailureAndACancelledWait(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	c, manager, epoch := managedTestCloud(t, testdump.Root(t), func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()

		return nil, req.Context().Err()
	})
	account := func() *gc.Client { return c.gc }

	stopped := new(lifecycle.Gate)
	stopped.Stop()

	notes, ok := AutoSyncAction{account: account, sync: testSync(t, testCoordinator(t, stopped), c)}.Run(t.Context(), epoch)
	if !ok || len(notes) != 1 || !strings.HasPrefix(notes[0], "sync failed: ") {
		t.Fatalf("start failure notes=%q ok=%t", notes, ok)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() {
		if notes, ok := (AutoSyncAction{account: account, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}).Run(ctx, epoch); ok || notes != nil {
			done <- errors.New("a cancelled wait was reported as finished")
		}

		close(done)
	}()

	<-started
	cancel()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The running sync may hold the watch for long, so a second one is refused first.
func TestASecondSyncDoesNotWaitForTheWatch(t *testing.T) {
	t.Parallel()

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), nil)
	c.gc = testdump.ConnectClient(t, "")
	jobs := testCoordinator(t, manager.Gate())

	_, err := manager.Use(t.Context(), func(ctx context.Context, _ *watchsession.Session) (any, error) {
		_, _, err := jobs.Start(ctx, SyncOptions{Epoch: epoch}, func(ctx context.Context, _ Progress) (*SyncResult, error) {
			<-ctx.Done()

			return nil, ctx.Err()
		})
		if err != nil {
			return nil, err
		}

		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		second := testSync(t, jobs, c)
		second.watch = manager

		_, err = StartSyncAction{second}.Run(ctx, SyncOptions{}, nil)

		return nil, err
	})
	if !errors.Is(err, ErrSyncBusy) {
		t.Fatalf("a second sync: %v", err)
	}
}
