package watchsession

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

func TestEpochBindingSurvivesRefreshAndCancelsOnDrop(t *testing.T) {
	t.Parallel()

	manager := NewManager(func(context.Context) (device.Device, error) { return &leaseDevice{}, nil })

	t.Cleanup(func() { closeManager(t, manager) })
	lease := acquireManagerLease(t, manager)
	epoch := lease.conn.epoch

	bound, release, err := manager.BindEpoch(t.Context(), epoch)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	lease.conn.Refresh()

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	if bound.Err() != nil {
		t.Fatal("cache Refresh invalidated connection binding")
	}

	manager.dropAt(epoch)

	select {
	case <-bound.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Drop did not cancel network/job scope")
	}

	if cause := context.Cause(bound); !errors.Is(cause, ErrSessionChanged) || !errors.Is(cause, device.ErrDisconnected) {
		t.Fatalf("epoch cause: %v", cause)
	}

	release()
	release()

	if _, _, err := manager.BindEpoch(t.Context(), epoch); !errors.Is(err, ErrSessionChanged) {
		t.Fatalf("old binding accepted: %v", err)
	}
}

func TestEpochErrorNamesOneReason(t *testing.T) {
	t.Parallel()

	manager := NewManager(func(context.Context) (device.Device, error) { return &leaseDevice{}, nil })

	t.Cleanup(func() { closeManager(t, manager) })
	lease := acquireManagerLease(t, manager)
	epoch := lease.conn.epoch

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}

	cause := errors.New("stopped by its owner")
	stopped, stop := context.WithCancelCause(t.Context())
	stop(cause)

	if live, ended := manager.EpochError(t.Context(), epoch), manager.EpochError(stopped, epoch); live != nil || !errors.Is(ended, cause) {
		t.Fatalf("live job = %v, stopped job = %v", live, ended)
	}

	manager.dropAt(epoch)

	for _, ctx := range []context.Context{t.Context(), stopped} {
		if err := manager.EpochError(ctx, epoch); !errors.Is(err, errEpochEnded) {
			t.Fatalf("job on a dropped connection = %v", err)
		}
	}
}

func TestEndOfAnEpochBindingLeavesTheCaller(t *testing.T) {
	t.Parallel()

	manager := NewManager(func(context.Context) (device.Device, error) { return &leaseDevice{}, nil })

	t.Cleanup(func() { closeManager(t, manager) })
	lease := acquireManagerLease(t, manager)

	bound, release, err := manager.BindEpoch(t.Context(), lease.conn.epoch)
	if err != nil {
		t.Fatal(err)
	}

	release()

	if !errors.Is(bound.Err(), context.Canceled) || t.Context().Err() != nil {
		t.Fatalf("bound context = %v, that of the caller = %v", bound.Err(), t.Context().Err())
	}

	if err := lease.release(); err != nil {
		t.Fatal(err)
	}
}
