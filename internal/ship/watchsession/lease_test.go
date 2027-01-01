package watchsession

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

type deadlineDevice struct {
	device.Device
	closes atomic.Int32
}

func (d *deadlineDevice) Close() error { d.closes.Add(1); return nil }

// testLease may be released before the test ends.
type testLease struct {
	*lease

	release func() error
}

func acquireManagerLease(t *testing.T, manager *Manager) testLease {
	t.Helper()

	held, err := manager.acquireAt(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	lease := testLease{lease: held, release: sync.OnceValue(held.release)}

	t.Cleanup(func() {
		if err := lease.release(); err != nil {
			t.Error(err)
		}
	})

	return lease
}

// patience is testdump.Patience; testdump imports this package.
const patience = time.Minute

func closeManager(t *testing.T, manager *Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), patience)
	defer cancel()

	if err := manager.Close(ctx); err != nil {
		t.Error(err)
	}
}

func TestALeaseLastsTenMinutesAndItsConnectionLonger(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		manager, opens := useManager(t, &leaseDevice{})
		t.Cleanup(func() { closeManager(t, manager) })

		start := time.Now()

		_, err := manager.Use(t.Context(), func(ctx context.Context, _ *Session) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != operationLimit {
			t.Fatalf("Use = %v after %v", err, time.Since(start))
		}

		if _, err := manager.Connect(t.Context()); err != nil || opens.Load() != 1 {
			t.Fatalf("Connect = %v after %d openings", err, opens.Load())
		}
	})
}

func TestCancelledAcquisitionClosesSessionRetiredMeanwhile(t *testing.T) {
	t.Parallel()

	dev := &deadlineDevice{}
	manager := NewManager(func(context.Context) (device.Device, error) { return dev, nil })

	t.Cleanup(func() { closeManager(t, manager) })

	lease, err := manager.acquireAt(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	epoch := lease.conn.epoch
	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	// A request holds the slot but has not become the active group yet when
	// the connection is dropped, so dropAt leaves the retired transport to it.
	manager.slot <- struct{}{}

	manager.dropAt(epoch)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := manager.lend(ctx, 0, func() {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("lend error = %v, want context.Canceled", err)
	}

	if closes := dev.closes.Load(); closes != 1 {
		t.Fatalf("retired transport closed %d times after the cancelled request left, want 1", closes)
	}

	if manager.CurrentEpoch() != 0 {
		t.Fatal("a retired session is still current")
	}
}
