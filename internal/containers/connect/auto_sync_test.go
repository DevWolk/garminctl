package connect

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

func signedIn() bool { return true }

func TestAutoSyncHaveNothingToDoWhenSignedOut(t *testing.T) {
	t.Parallel()

	coordinator := NewSyncCoordinator(t.Context(), new(lifecycle.Gate))
	t.Cleanup(func() { _ = coordinator.Close(context.WithoutCancel(t.Context())) })

	runner := func(SyncOptions, Progress) SyncRunner {
		t.Error("signed-out plug-in started a sync")

		return func(context.Context, Progress) (*SyncResult, error) { return nil, nil }
	}

	if notes, ok := (AutoSyncAction{signedIn: func() bool { return false }, jobs: coordinator, run: runner}).Run(t.Context(), 3); !ok || notes != nil {
		t.Fatalf("notes=%q ok=%t", notes, ok)
	}
}

func TestAutoSyncDescribeFinishedJob(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		result *SyncResult
		err    error
		want   []string
	}{
		{
			name: "work done", result: &SyncResult{Upload: &UploadResult{Uploaded: 2}, Pulled: []PulledFile{{Path: "GARMIN/NewFiles/A.FIT"}}, Errors: []string{"one"}},
			want: []string{"2 file(s) uploaded to Garmin Connect", "1 item(s) from Connect written to the watch", "1 sync error(s)"},
		},
		{
			name: "failed transfers", result: &SyncResult{Upload: &UploadResult{Failed: 1}, Pulled: []PulledFile{{Error: "watch full"}, {Error: "watch full"}}},
			want: []string{"1 upload(s) failed", "2 item(s) from Connect not written: watch full"},
		},
		{name: "nothing new", result: &SyncResult{Upload: &UploadResult{}}},
		{name: "failed", err: errors.New("synthetic failure"), want: []string{"sync failed: synthetic failure"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			coordinator := NewSyncCoordinator(t.Context(), new(lifecycle.Gate))
			t.Cleanup(func() { _ = coordinator.Close(context.WithoutCancel(t.Context())) })

			var got []SyncOptions

			runner := func(options SyncOptions, _ Progress) SyncRunner {
				got = append(got, options)

				return func(context.Context, Progress) (*SyncResult, error) { return tt.result, tt.err }
			}

			notes, ok := (AutoSyncAction{signedIn: signedIn, jobs: coordinator, run: runner}).Run(t.Context(), 7)
			if !ok || !slices.Equal(notes, tt.want) || len(got) != 1 || got[0] != (SyncOptions{Upload: true, Download: true, Epoch: 7}) {
				t.Fatalf("notes=%q ok=%t runner calls=%+v", notes, ok, got)
			}
		})
	}
}

func TestAutoSyncReportStartFailureAndCancellation(t *testing.T) {
	t.Parallel()

	gate := new(lifecycle.Gate)
	gate.Stop()

	stopped := NewSyncCoordinator(t.Context(), gate)
	started := make(chan struct{})
	runner := func(SyncOptions, Progress) SyncRunner {
		return func(ctx context.Context, _ Progress) (*SyncResult, error) {
			close(started)
			<-ctx.Done()

			return nil, ctx.Err()
		}
	}

	if notes, ok := (AutoSyncAction{signedIn: signedIn, jobs: stopped, run: runner}).Run(t.Context(), 1); !ok || len(notes) != 1 || notes[0][:len("sync failed: ")] != "sync failed: " {
		t.Fatalf("start failure notes=%q ok=%t", notes, ok)
	}

	coordinator := NewSyncCoordinator(t.Context(), new(lifecycle.Gate))
	t.Cleanup(func() { _ = coordinator.Close(context.WithoutCancel(t.Context())) })

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		if notes, ok := (AutoSyncAction{signedIn: signedIn, jobs: coordinator, run: runner}).Run(ctx, 1); ok || notes != nil {
			t.Errorf("cancelled wait notes=%q ok=%t", notes, ok)
		}
	}()

	<-started
	cancel()
	<-done
}
