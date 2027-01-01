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
	"github.com/DevWolk/garminctl/internal/ship/testdump"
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
	case <-time.After(testdump.Patience):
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
	}, t.TempDir())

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

// slowWrite needs some time for a file. Like a transport it goes on without its caller.
// When the watch is closed under it, it needs a moment to end.
type slowWrite struct {
	device.Device

	time             time.Duration
	started, aborted chan struct{}
	written, closed  bool
}

func (d *slowWrite) Abort() { close(d.aborted) }

func (d *slowWrite) Close() error {
	d.closed = true

	return d.Device.Close()
}

func (d *slowWrite) Write(context.Context, string, []byte) error {
	close(d.started)

	select {
	case <-d.aborted:
		time.Sleep(200 * time.Millisecond)

		return device.ErrDisconnected
	case <-time.After(d.time):
		d.written = true

		return nil
	}
}

// A command has three seconds to close. A write that ends within two is finished; a
// longer one is cut off early enough for the transport to end it.
func TestAStartedWriteEndsBeforeTheWatchIsClosed(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		write, close time.Duration
		written      bool
	}{
		"a small file": {write: 500 * time.Millisecond, close: 500 * time.Millisecond, written: true},
		"a large file": {write: time.Minute, close: 2200 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testStartedWrite(t, tt.write, tt.close, tt.written)
		})
	}
}

func testStartedWrite(t *testing.T, write, closing time.Duration, written bool) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		files, err := device.NewDirFS(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		watch := &slowWrite{Device: files, time: write, started: make(chan struct{}), aborted: make(chan struct{})}
		runtime := New(t.Context(), func(context.Context) (device.Device, error) { return watch, nil }, t.TempDir())

		go func() {
			_, _ = runtime.Manager().Use(runtime.Context(), func(ctx context.Context, sess *watchsession.Session) (any, error) {
				return nil, sess.WriteFile(ctx, "file", []byte("data"))
			})
		}()

		<-watch.started

		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()

		start := time.Now()
		if err := runtime.Close(ctx); (err == nil) != written || watch.written != written || !watch.closed || time.Since(start) != closing {
			t.Fatalf("closed after %s with %v, written: %t, closed: %t", time.Since(start), err, watch.written, watch.closed)
		}
	})
}

func TestAStoppedRuntimeAdmitsNoWork(t *testing.T) {
	t.Parallel()

	runtime := New(t.Context(), nil, t.TempDir())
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

	runtime := New(t.Context(), nil, t.TempDir())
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
