package watchsession

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

type leaseDevice struct {
	reads        atomic.Int32
	closes       atomic.Int32
	aborts       atomic.Int32
	closeErr     error
	readErr      error
	closing      func()
	readEntered  chan struct{}
	aborted      chan struct{}
	readOnce     sync.Once
	abortOnce    sync.Once
	closeEntered chan struct{}
	closeRelease chan struct{}
}

func (*leaseDevice) Info() device.Info                                    { return device.Info{ID: "lease-test"} }
func (*leaseDevice) List(context.Context, string) ([]device.Entry, error) { return nil, nil }
func (*leaseDevice) Stat(context.Context, string) (device.Entry, error) {
	return device.Entry{Name: "GARMIN", Dir: true}, nil
}

func (d *leaseDevice) Read(ctx context.Context, _ string) ([]byte, error) {
	d.reads.Add(1)

	if d.readErr != nil {
		return nil, d.readErr
	}

	if d.readEntered != nil {
		d.readOnce.Do(func() { close(d.readEntered) })

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-d.aborted:
			return nil, device.ErrDisconnected
		}
	}

	return []byte("sample"), nil
}
func (*leaseDevice) Write(context.Context, string, []byte) error { return nil }
func (*leaseDevice) Delete(context.Context, string) error        { return nil }
func (*leaseDevice) Mkdir(context.Context, string) error         { return nil }
func (d *leaseDevice) Close() error {
	d.closes.Add(1)

	if d.closing != nil {
		d.closing()
	}

	if d.closeEntered != nil {
		close(d.closeEntered)
	}

	if d.closeRelease != nil {
		<-d.closeRelease
	}

	return d.closeErr
}

func (d *leaseDevice) Abort() {
	d.aborts.Add(1)

	if d.aborted != nil {
		d.abortOnce.Do(func() { close(d.aborted) })
	}
}

func TestLeaseQueueCancellationPreservesConnectionAndAdmission(t *testing.T) {
	t.Parallel()

	dev := &leaseDevice{}

	var opens atomic.Int32

	manager := NewManager(func(context.Context) (device.Device, error) { opens.Add(1); return dev, nil })

	t.Cleanup(func() { closeManager(t, manager) })
	first := acquireManagerLease(t, manager)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if _, err := manager.acquireAt(ctx, 0); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, device.ErrDisconnected) {
		t.Fatalf("queued cancellation: %v", err)
	}

	if snapshot := manager.Gate().Snapshot(); snapshot.Operations != 1 {
		t.Fatalf("queued permit leaked: %+v", snapshot)
	}

	if dev.closes.Load() != 0 || dev.reads.Load() != 0 || opens.Load() != 1 {
		t.Fatal("cancelled waiter touched the transport")
	}

	epoch, session := first.conn.epoch, first.conn
	if err := first.release(); err != nil {
		t.Fatal(err)
	}

	next := acquireManagerLease(t, manager)
	if next.conn.epoch != epoch || next.conn != session || opens.Load() != 1 {
		t.Fatal("waiter cancellation replaced a healthy connection")
	}
}

func TestDropCancelsGroupClosesOnReleaseAndRejectsOldEpoch(t *testing.T) {
	t.Parallel()

	old := &leaseDevice{readEntered: make(chan struct{}), aborted: make(chan struct{})}
	fresh := &leaseDevice{}

	var opens atomic.Int32

	manager := NewManager(func(context.Context) (device.Device, error) {
		if opens.Add(1) == 1 {
			return old, nil
		}

		return fresh, nil
	})

	t.Cleanup(func() { closeManager(t, manager) })
	lease := acquireManagerLease(t, manager)
	epoch := lease.conn.epoch
	readDone := make(chan error, 1)

	go func() { _, err := lease.conn.ReadFile(lease.ctx, "GARMIN/test"); readDone <- err }()

	<-old.readEntered

	manager.dropAt(epoch)

	if !errors.Is(lease.ctx.Err(), context.Canceled) {
		t.Fatal("Drop let the operations of the group go on")
	}

	if manager.CurrentEpoch() != 0 || old.closes.Load() != 0 || old.aborts.Load() != 1 {
		t.Fatalf("Drop closed an actively owned group, retained it as current or let its transfer run (%d aborts)", old.aborts.Load())
	}

	if err := <-readDone; !errors.Is(err, context.Canceled) && !errors.Is(err, device.ErrDisconnected) {
		t.Fatalf("dropped read: %v", err)
	}

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	if old.closes.Load() != 1 {
		t.Fatal("retired connection was not closed by its owner")
	}

	if _, err := manager.acquireAt(t.Context(), epoch); !errors.Is(err, ErrSessionChanged) || opens.Load() != 1 {
		t.Fatalf("old job reopened: %v opens=%d", err, opens.Load())
	}

	next := acquireManagerLease(t, manager)
	if next.conn.epoch == epoch {
		t.Fatal("replacement reused epoch")
	}

	manager.dropAt(epoch)

	if manager.current != next.conn || fresh.closes.Load() != 0 {
		t.Fatal("delayed old error dropped replacement")
	}
}

func TestCloseDeadlineLeavesOwnedCleanupAndLaterJoin(t *testing.T) {
	t.Parallel()

	dev := &leaseDevice{}
	manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })
	lease := acquireManagerLease(t, manager)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := manager.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Close did not wait for held lease: %v", err)
	}

	if !errors.Is(lease.ctx.Err(), context.Canceled) || dev.closes.Load() != 0 {
		t.Fatal("Close did not cancel ownership or closed it prematurely")
	}

	if _, err := manager.acquireAt(t.Context(), 0); !errors.Is(err, lifecycle.ErrStopped) {
		t.Fatalf("closed manager admitted work: %v", err)
	}

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	closeManager(t, manager)
	closeManager(t, manager)

	if dev.closes.Load() != 1 || dev.aborts.Load() != 1 {
		t.Fatalf("cleanup count closes=%d aborts=%d", dev.closes.Load(), dev.aborts.Load())
	}
}

func TestCloseCancelsOpenAndRejectsLatePublication(t *testing.T) {
	t.Parallel()

	entered, finish := make(chan struct{}), make(chan struct{})
	dev := &leaseDevice{}
	manager := NewManager(func(context.Context) (device.Device, error) { close(entered); <-finish; return dev, nil })
	opened := make(chan error, 1)

	go func() {
		lease, err := manager.acquireAt(t.Context(), 0)
		if lease != nil {
			_ = lease.release()
		}

		opened <- err
	}()

	<-entered

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := manager.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pending open Close: %v", err)
	}

	close(finish)

	if err := <-opened; !errors.Is(err, lifecycle.ErrStopped) {
		t.Fatalf("late open published: %v", err)
	}

	closeManager(t, manager)

	if manager.CurrentEpoch() != 0 || dev.closes.Load() != 1 || manager.Gate().Snapshot().Operations != 0 {
		t.Fatal("late opened transport or admission leaked")
	}
}

// An abort kills the process behind a transport. An idle one ends by itself.
func TestAnIdleConnectionIsClosedAndNotAborted(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(*Manager) error{
		"drop":  func(m *Manager) error { m.Drop(); return nil },
		"close": func(m *Manager) error { return m.Close(t.Context()) },
	} {
		dev := &leaseDevice{}
		manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })

		if err := acquireManagerLease(t, manager).release(); err != nil {
			t.Fatal(err)
		}

		if err := end(manager); err != nil || dev.closes.Load() != 1 || dev.aborts.Load() != 0 {
			t.Errorf("%s: %v, %d closes, %d aborts", name, err, dev.closes.Load(), dev.aborts.Load())
		}
	}
}

func TestAWatchOpenedForACallerWhoLeftIsClosed(t *testing.T) {
	t.Parallel()

	ctx, leave := context.WithCancel(t.Context())
	dev := &leaseDevice{}
	manager := NewManager(func(context.Context) (device.Device, error) { leave(); return dev, nil })

	t.Cleanup(func() { closeManager(t, manager) })

	if _, err := manager.Connect(ctx); !errors.Is(err, context.Canceled) || manager.CurrentEpoch() != 0 || dev.closes.Load() != 1 {
		t.Fatalf("connect = %v, epoch %d, %d closes", err, manager.CurrentEpoch(), dev.closes.Load())
	}
}

// The watch goes and its transport does not close while someone waits who can do
// without a watch.
func TestUseCurrentGoesOnWithoutTheWatchThatEndedMeanwhile(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		stuck := errors.New("cleanup timed out")
		manager := NewManager(func(context.Context) (device.Device, error) {
			return &leaseDevice{readErr: device.ErrDisconnected, closeErr: stuck}, nil
		})
		working, lose := make(chan struct{}), make(chan struct{})
		lost, waited := make(chan error, 1), make(chan error, 1)

		go func() {
			_, err := manager.Use(t.Context(), func(ctx context.Context, sess *Session) ([]byte, error) {
				close(working)
				<-lose

				return sess.ReadFile(ctx, "GARMIN/test")
			})
			lost <- err
		}()

		<-working

		go func() {
			_, err := manager.UseCurrent(t.Context(), func(_ context.Context, sess *Session) (bool, error) {
				if sess != nil {
					return false, errors.New("got the lost watch")
				}

				return true, nil
			})
			waited <- err
		}()

		synctest.Wait() // it waits for the watch now
		close(lose)

		if err := <-lost; !errors.Is(err, device.ErrDisconnected) || !errors.Is(err, stuck) {
			t.Fatalf("the use that lost the watch = %v", err)
		}

		if err := <-waited; err != nil {
			t.Fatalf("the use that waited = %v", err)
		}

		if _, err := manager.Connect(t.Context()); !errors.Is(err, stuck) || strings.Count(err.Error(), stuck.Error()) != 1 {
			t.Fatalf("connect after a failed cleanup = %v", err)
		}
	})
}

func TestCloseDeadlineAlsoBoundsRetiredTransportCleanup(t *testing.T) {
	t.Parallel()

	dev := &leaseDevice{closeEntered: make(chan struct{}), closeRelease: make(chan struct{})}
	manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	lease, err := manager.acquireAt(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := manager.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked device Close ignored caller deadline: %v", err)
	}

	<-dev.closeEntered
	close(dev.closeRelease)
	closeManager(t, manager)

	if dev.closes.Load() != 1 {
		t.Fatal("pending cleanup was started twice")
	}
}

func TestFailedRetiredCloseBlocksReplacement(t *testing.T) {
	t.Parallel()

	closeErr := errors.New("synthetic close failure")
	dev := &leaseDevice{closeErr: closeErr}

	var opens atomic.Int32

	manager := NewManager(func(context.Context) (device.Device, error) { opens.Add(1); return dev, nil })

	lease, err := manager.acquireAt(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	epoch := lease.conn.epoch
	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	manager.dropAt(epoch)

	if _, err := manager.acquireAt(t.Context(), 0); !errors.Is(err, closeErr) || opens.Load() != 1 {
		t.Fatalf("unsafe replacement: %v opens=%d", err, opens.Load())
	}

	if err := manager.Close(t.Context()); !errors.Is(err, closeErr) {
		t.Fatalf("shutdown hid failed close: %v", err)
	}
}

func TestDropRacingReleaseCannotMissRetiredCleanup(t *testing.T) {
	t.Parallel()

	for range 100 {
		dev := &leaseDevice{}
		manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })

		lease, err := manager.acquireAt(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		released, dropped := make(chan error, 1), make(chan struct{})

		go func() { <-start; released <- lease.release() }()
		go func() { <-start; manager.dropAt(lease.conn.epoch); close(dropped) }()

		close(start)
		<-dropped

		if err := <-released; err != nil {
			t.Fatal(err)
		}

		if dev.closes.Load() != 1 {
			t.Fatalf("retired cleanup missed: closes=%d", dev.closes.Load())
		}

		closeManager(t, manager)
	}
}

type groupedLeaseDevice struct {
	leaseDevice
	mu     sync.Mutex
	events []string
}

func (d *groupedLeaseDevice) Read(context.Context, string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.events = append(d.events, "read current")

	return []byte("current"), nil
}

func (d *groupedLeaseDevice) Write(_ context.Context, path string, _ []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.events = append(d.events, path)

	return nil
}

func TestLeaseKeepsReadModifyWriteTogetherAgainstQueuedMutation(t *testing.T) {
	t.Parallel()

	dev := &groupedLeaseDevice{}
	manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	t.Cleanup(func() { closeManager(t, manager) })

	first := acquireManagerLease(t, manager)
	if _, err := first.conn.ReadFile(first.ctx, "OUT.BIN"); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() {
		second, err := manager.acquireAt(t.Context(), first.conn.epoch)
		if err != nil {
			done <- err
			return
		}

		err = second.conn.WriteFile(second.ctx, "competing mutation", nil)
		done <- errors.Join(err, second.release())
	}()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()

	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()

	for manager.Gate().Snapshot().Operations != 2 {
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("competing operation did not reserve its queued lease")
		}
	}

	if err := first.conn.WriteFile(first.ctx, "dependent IN.BIN", nil); err != nil {
		t.Fatal(err)
	}

	if err := first.release(); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	dev.mu.Lock()
	defer dev.mu.Unlock()

	if got := strings.Join(dev.events, " -> "); got != "read current -> dependent IN.BIN -> competing mutation" {
		t.Fatalf("dependent steps interleaved: %s", got)
	}
}
