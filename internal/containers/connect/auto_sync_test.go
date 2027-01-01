package connect

import (
	"context"
	"errors"
	"net/http"
	"os"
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

const signedOutNote = "nothing synced, you are signed out of Garmin Connect"

func testCoordinator(t *testing.T, gate *lifecycle.Gate) *SyncCoordinator {
	t.Helper()

	coordinator := NewSyncCoordinator(t.Context(), gate)
	t.Cleanup(func() { _ = coordinator.Close(context.WithoutCancel(t.Context())) })

	return coordinator
}

func TestAutoSyncStartsNoSyncWithoutASignIn(t *testing.T) {
	t.Parallel()

	damaged := filepath.Join(t.TempDir(), "damaged.json")
	if err := os.WriteFile(damaged, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name, store string
		note        string
		failed      bool
	}{
		{name: "signed out", store: filepath.Join(t.TempDir(), "missing.json"), note: signedOutNote},
		{name: "damaged file", store: damaged, note: "sync failed: read Garmin Connect session: unexpected end of JSON input", failed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			account := gc.New(tt.store)
			action := AutoSyncAction{account: func() *gc.Client { return account }, sync: SyncSubAction{
				jobs: testCoordinator(t, new(lifecycle.Gate)),
				cloudFor: func(watchsession.ConnectionEpoch) *Cloud {
					t.Error("a plug-in without a sign-in started a sync")

					return nil
				},
			}}

			if notes, failed := action.Run(t.Context(), 3); failed != tt.failed || !slices.Equal(notes, []string{tt.note}) {
				t.Fatalf("notes=%q failed=%t", notes, failed)
			}
		})
	}
}

// Somebody signed out in a terminal to turn the sync off, and the server finds it out
// during the sync.
func TestAutoSyncFollowsASignOutInAnotherProcess(t *testing.T) {
	t.Parallel()

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), nil)
	store := signInFile(t, "sync@example.invalid", -time.Hour)
	c.gc = clientOf(t, store, func(req *http.Request) (*http.Response, error) {
		t.Errorf("request after the sign-out: %s", req.URL)

		return nil, errors.New("signed out")
	})

	if err := os.Remove(store); err != nil {
		t.Fatal(err)
	}

	action := AutoSyncAction{account: func() *gc.Client { return c.gc }, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}

	if notes, failed := action.Run(t.Context(), epoch); failed || !slices.Equal(notes, []string{signedOutNote}) {
		t.Fatalf("notes=%q failed=%t", notes, failed)
	}
}

// What Garmin took before somebody signed out is not "nothing".
func TestAutoSyncTellsWhatWasMovedBeforeASignOut(t *testing.T) {
	t.Parallel()

	var c *Cloud

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), func(req *http.Request) (*http.Response, error) {
		resp := syncResponse(req, []byte(`{}`))
		resp.StatusCode = http.StatusCreated

		return resp, c.gc.Logout()
	})
	action := AutoSyncAction{account: func() *gc.Client { return c.gc }, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}

	notes, failed := action.Run(t.Context(), epoch)
	if want := []string{"1 file(s) uploaded to Garmin Connect", "the rest waits, you are signed out of Garmin Connect"}; failed || !slices.Equal(notes, want) {
		t.Fatalf("notes=%q failed=%t", notes, failed)
	}
}

// The sign-out can come before the sync has done anything, so there is no result.
func TestSyncNotesWithoutAResult(t *testing.T) {
	t.Parallel()

	if notes, failed := syncNotes(SyncSnapshot{Error: gc.ErrNotLoggedIn.Error()}); failed || !slices.Equal(notes, []string{signedOutNote}) {
		t.Fatalf("notes=%q failed=%t", notes, failed)
	}
}

func TestAutoSyncUploadsAndDownloadsOnTheConnectionOfTheWatch(t *testing.T) {
	t.Parallel()

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), nil)
	c.gc = testdump.ConnectClient(t, "")
	action := AutoSyncAction{account: func() *gc.Client { return c.gc }, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}

	notes, failed := action.Run(t.Context(), epoch)
	if want := []string{"1 file(s) uploaded to Garmin Connect", "1 item(s) from Connect written to the watch"}; failed || !slices.Equal(notes, want) {
		t.Fatalf("notes=%q failed=%t", notes, failed)
	}
}

// Every file and the queue fail on their own then, and the sync ends without an error.
func TestAutoSyncWithoutANetworkHasFailed(t *testing.T) {
	t.Parallel()

	c, manager, epoch := managedTestCloud(t, testdump.ConnectRoot(t), func(*http.Request) (*http.Response, error) { return nil, errors.New("no such host") })
	action := AutoSyncAction{account: func() *gc.Client { return c.gc }, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}

	notes, failed := action.Run(t.Context(), epoch)
	if want := []string{"1 upload(s) failed", "1 sync error(s)"}; !failed || !slices.Equal(notes, want) {
		t.Fatalf("notes=%q failed=%t, want %q", notes, failed, want)
	}
}

func TestSyncNotesDescribeTheOutcome(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		state  SyncSnapshot
		want   []string
		failed bool
	}{
		{
			name: "work done", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{Uploaded: 2}, Pulled: []PulledFile{{Path: "GARMIN/NewFiles/A.FIT"}}, Errors: []string{"one"}}},
			want: []string{"2 file(s) uploaded to Garmin Connect", "1 item(s) from Connect written to the watch", "1 sync error(s)"},
		},
		{
			name: "failed transfers", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{Failed: 1}, Pulled: []PulledFile{{Error: "watch full"}, {Error: "watch full"}}}},
			want: []string{"1 upload(s) failed", "2 item(s) from Connect failed: watch full"}, failed: true,
		},
		{
			name: "failed in part", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{Failed: 1}, Pulled: []PulledFile{{Path: "GARMIN/NewFiles/A.FIT"}}}},
			want: []string{"1 upload(s) failed", "1 item(s) from Connect written to the watch"},
		},
		{name: "nothing new", state: SyncSnapshot{Result: &SyncResult{Upload: &UploadResult{}}}},
		{name: "failed", state: SyncSnapshot{Error: "synthetic failure"}, want: []string{"sync failed: synthetic failure"}, failed: true},
		{name: "refused sign-in", state: SyncSnapshot{Error: "not signed in to Garmin Connect: the saved session was rejected"}, want: []string{"sync failed: not signed in to Garmin Connect: the saved session was rejected"}, failed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if notes, failed := syncNotes(tt.state); !slices.Equal(notes, tt.want) || failed != tt.failed {
				t.Fatalf("notes=%q failed=%t, want %q, %t", notes, failed, tt.want, tt.failed)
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

	notes, failed := AutoSyncAction{account: account, sync: testSync(t, testCoordinator(t, stopped), c)}.Run(t.Context(), epoch)
	if !failed || len(notes) != 1 || !strings.HasPrefix(notes[0], "sync failed: ") {
		t.Fatalf("start failure notes=%q failed=%t", notes, failed)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() {
		if notes, failed := (AutoSyncAction{account: account, sync: testSync(t, testCoordinator(t, manager.Gate()), c)}).Run(ctx, epoch); failed || notes != nil {
			done <- errors.New("a cancelled wait has an outcome")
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
		_, err := jobs.Start(ctx, SyncOptions{Epoch: epoch}, func(ctx context.Context, _ Progress) (*SyncResult, error) {
			<-ctx.Done()

			return nil, ctx.Err()
		})
		if err != nil {
			return nil, err
		}

		ctx, cancel := context.WithTimeout(ctx, testdump.Patience)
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
