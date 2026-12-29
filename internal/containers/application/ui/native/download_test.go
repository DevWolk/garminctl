package native_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/application"
	applicationnative "github.com/DevWolk/garminctl/internal/containers/application/ui/native"
)

func waitDownload(t *testing.T, s *applicationnative.Service) *applicationnative.DownloadState {
	t.Helper()

	timer := time.NewTimer(time.Second)
	defer timer.Stop()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for {
		state, err := s.DownloadStatus()
		if err != nil {
			t.Fatal(err)
		}

		if !state.Active {
			return state
		}

		select {
		case <-timer.C:
			t.Fatal("download did not finish")
		case <-ticker.C:
		}
	}
}

func nativeDownload(t *testing.T, c *computer) *applicationnative.Service {
	t.Helper()
	return applicationnative.NewService(&windowFixture{current: t.Context}, c.factory)
}

func TestNativeDownloadCancellationWaitsForCleanupAndRejectsSecondStart(t *testing.T) {
	t.Parallel()

	entered, cleanup := make(chan struct{}), make(chan struct{})
	releaseCleanup := sync.OnceFunc(func() { close(cleanup) })
	t.Cleanup(releaseCleanup)

	c := &computer{download: func(ctx context.Context, release application.Release, target application.DownloadTarget, p func(application.DownloadProgress)) (*application.DownloadResult, error) {
		if release.Tag != selectedTestTag || target.IncludePrerelease {
			t.Error("selection changed")
		}

		p(application.DownloadProgress{Phase: "downloading", Written: 2, Total: 3})
		close(entered)
		<-ctx.Done()
		<-cleanup

		return nil, ctx.Err()
	}}
	service := nativeDownload(t, c)

	initial, err := service.StartDownload(selectedTestTag, false)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("worker did not enter")
	}

	if _, err := service.StartDownload(selectedTestTag, false); err == nil {
		t.Fatal("second download admitted")
	}

	canceling, err := service.CancelDownload(initial.ID)
	if err != nil || !canceling.Active || canceling.Phase != installPhaseCanceling {
		t.Fatalf("cancel=%+v %v", canceling, err)
	}

	current, err := service.DownloadStatus()
	if err != nil || !current.Active || current.Phase != installPhaseCanceling {
		t.Fatalf("cleanup bypassed: %+v %v", current, err)
	}

	releaseCleanup()

	if state := waitDownload(t, service); state.Phase != "canceled" || state.Result != nil {
		t.Fatalf("terminal=%+v", state)
	}
}

func TestNativeDownloadSnapshotsAndStaleCancelDoNotChangeSuccessor(t *testing.T) {
	t.Parallel()

	var callbacks []func(application.DownloadProgress)

	c := &computer{download: func(_ context.Context, release application.Release, _ application.DownloadTarget, p func(application.DownloadProgress)) (*application.DownloadResult, error) {
		callbacks = append(callbacks, p)
		return &application.DownloadResult{Tag: release.Tag, CacheID: "cache", Digest: "digest", Bytes: 3}, nil
	}}
	service := nativeDownload(t, c)

	first, err := service.StartDownload(selectedTestTag, false)
	if err != nil {
		t.Fatal(err)
	}

	snapshot := waitDownload(t, service)
	if snapshot.Phase != "ready" || snapshot.Result == nil {
		t.Fatalf("ready=%+v", snapshot)
	}

	snapshot.Result.Tag = "mutated"

	unchanged, err := service.DownloadStatus()
	if err != nil || unchanged.Result.Tag != selectedTestTag {
		t.Fatalf("snapshot alias=%+v %v", unchanged, err)
	}

	second, err := service.StartDownload(successorTestTag, false)
	if err != nil {
		t.Fatal(err)
	}

	if first.ID == second.ID {
		t.Fatal("operation ID reused")
	}

	if _, err := service.CancelDownload(first.ID); err == nil {
		t.Fatal("stale cancellation accepted")
	}

	terminal := waitDownload(t, service)

	callbacks[0](application.DownloadProgress{Phase: "downloading", Written: 99, Total: 100})

	current, err := service.DownloadStatus()
	if err != nil || current.ID != second.ID || current.Phase != "ready" || current.Result.Tag != terminal.Result.Tag {
		t.Fatalf("stale callback changed successor=%+v %v", current, err)
	}
}

func TestNativeDownloadDisabledAndWindowCancellation(t *testing.T) {
	t.Parallel()
	service := nativeDownload(t, &computer{disabled: "No compiled key"})

	state, err := service.DownloadStatus()
	if err != nil || state.DisabledReason != "No compiled key" {
		t.Fatalf("disabled=%+v %v", state, err)
	}

	if _, err := service.StartDownload(selectedTestTag, false); err == nil {
		t.Fatal("missing key started a worker")
	}

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	window := &windowFixture{current: func() context.Context { return ctx }}
	entered := make(chan struct{})
	c := &computer{download: func(ctx context.Context, _ application.Release, _ application.DownloadTarget, _ func(application.DownloadProgress)) (*application.DownloadResult, error) {
		close(entered)
		<-ctx.Done()

		return nil, ctx.Err()
	}}

	service = applicationnative.NewService(window, c.factory)
	if _, err := service.StartDownload(selectedTestTag, false); err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("not entered")
	}

	cancel()

	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for window.releases.Load() != 1 {
		select {
		case <-deadline.C:
			t.Fatal("window lease not released after cancel")
		case <-ticker.C:
		}
	}

	if _, err := service.DownloadStatus(); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed window admitted: %v", err)
	}
}
