package process

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// orderDevice records whether the watch closed before the sync job finished.
type orderDevice struct {
	device.Device
	jobFinished     <-chan struct{}
	closedBeforeJob atomic.Bool
	closes          atomic.Int32
}

func (d *orderDevice) Close() error {
	select {
	case <-d.jobFinished:
	default:
		d.closedBeforeJob.Store(true)
	}

	d.closes.Add(1)

	return d.Device.Close()
}

func waitBarrier(t *testing.T, reached <-chan struct{}) {
	t.Helper()

	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("barrier was not reached")
	}
}

func TestRuntimeShutdownJoinsJobBeforeDeviceClose(t *testing.T) {
	t.Parallel()

	finished := make(chan struct{})
	root := t.TempDir()
	dev := &orderDevice{jobFinished: finished}
	runtime := New(t.Context(), func(context.Context) (device.Device, error) {
		inner, err := device.NewDirFS(root)
		dev.Device = inner

		return dev, err
	})

	epoch, err := runtime.Manager().Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})

	job, err := runtime.Sync.Start(t.Context(), connect.SyncOptions{Epoch: epoch}, func(ctx context.Context, _ connect.Progress) (*connect.SyncResult, error) {
		close(started)
		<-ctx.Done()
		close(finished)

		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}

	waitBarrier(t, started)

	if err := runtime.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err := job.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("job error: %v", err)
	}

	if dev.closedBeforeJob.Load() || dev.closes.Load() != 1 {
		t.Fatal("device closed before job joined")
	}

	if snapshot := runtime.Manager().Gate().Snapshot(); snapshot.State != lifecycle.Closed || snapshot.Jobs != 0 || snapshot.Operations != 0 {
		t.Fatalf("runtime did not drain: %+v", snapshot)
	}
}

// slowWrite needs half a second for a file. Like a transport it goes on without its
// caller, and ends when the watch is closed under it.
type slowWrite struct {
	device.Device

	started, aborted chan struct{}
	written          bool
}

func (d *slowWrite) Abort() { close(d.aborted) }

func (d *slowWrite) Write(context.Context, string, []byte) error {
	close(d.started)

	select {
	case <-d.aborted:
		return device.ErrDisconnected
	case <-time.After(500 * time.Millisecond):
		d.written = true

		return nil
	}
}

func TestAStartedWriteEndsBeforeTheWatchIsClosed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		files, err := device.NewDirFS(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		watch := &slowWrite{Device: files, started: make(chan struct{}), aborted: make(chan struct{})}
		runtime := New(t.Context(), func(context.Context) (device.Device, error) { return watch, nil })

		go func() {
			_, _ = runtime.Manager().Use(runtime.Context(), func(ctx context.Context, sess *watchsession.Session) (any, error) {
				return nil, sess.WriteFile(ctx, "file", []byte("data"))
			})
		}()

		<-watch.started

		if err := runtime.Close(t.Context()); err != nil || !watch.written {
			t.Fatalf("closed with %v, written: %t", err, watch.written)
		}
	})
}

func TestAStoppedRuntimeAdmitsNoWork(t *testing.T) {
	t.Parallel()

	runtime := New(t.Context(), nil)
	runtime.Stop()

	if _, err := runtime.Manager().Connect(t.Context()); !errors.Is(err, lifecycle.ErrStopped) {
		t.Fatalf("work admitted after stop: %v", err)
	}

	if err := runtime.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeIncompleteShutdownRetainsJobOwnership(t *testing.T) {
	t.Parallel()

	runtime := New(t.Context(), nil)
	gate := make(chan struct{})

	release := sync.OnceFunc(func() { close(gate) })
	defer release()

	started := make(chan struct{})

	_, err := runtime.Sync.Start(t.Context(), connect.SyncOptions{}, func(context.Context, connect.Progress) (*connect.SyncResult, error) {
		close(started)
		<-gate

		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	waitBarrier(t, started)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := runtime.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unfinished shutdown: %v", err)
	}

	if runtime.Manager().Gate().Snapshot().Jobs != 1 {
		t.Fatal("unfinished job lost admission")
	}

	release()

	if err := runtime.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
