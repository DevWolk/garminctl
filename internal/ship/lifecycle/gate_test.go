package lifecycle

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestShutdownJoinsQueuedOperationsAndJobs(t *testing.T) {
	t.Parallel()

	var gate Gate

	active, err := gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	queued, err := gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	job, err := gate.EnterJob(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got := gate.Snapshot(); got != (Snapshot{State: Running, Operations: 2, Jobs: 1}) {
		t.Fatalf("admitted work: %+v", got)
	}

	gate.Stop()
	active()
	queued()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := gate.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown did not await registered job: %v", err)
	}

	if got := gate.Snapshot(); got != (Snapshot{State: Stopping, Jobs: 1}) {
		t.Fatalf("premature drain: %+v", got)
	}

	job()

	if err := gate.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := gate.Snapshot(); got != (Snapshot{State: Closed}) {
		t.Fatalf("drained state: %+v", got)
	}
}

func TestReleaseIsConcurrentAndIdempotent(t *testing.T) {
	t.Parallel()

	var gate Gate

	release, err := gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	other, err := gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other()

	var workers sync.WaitGroup
	for range 16 {
		workers.Go(release)
	}

	workers.Wait()

	if got := gate.Snapshot(); got != (Snapshot{State: Running, Operations: 1}) {
		t.Fatalf("duplicate release changed the count: %+v", got)
	}
}

func TestAStoppedGateAdmitsNothing(t *testing.T) {
	t.Parallel()

	var gate Gate

	held, err := gate.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	gate.Stop()

	// While the last work ends and after it.
	for _, last := range []func(){held, func() {}} {
		for _, enter := range []func(context.Context) (func(), error){gate.Enter, gate.EnterJob} {
			if _, err := enter(t.Context()); !errors.Is(err, ErrStopped) {
				t.Fatalf("admitted in %+v: %v", gate.Snapshot(), err)
			}
		}

		last()
	}

	if err := gate.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCancelledAdmissionLeavesNoPermit(t *testing.T) {
	t.Parallel()

	var gate Gate

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, enter := range []func(context.Context) (func(), error){gate.Enter, gate.EnterJob} {
		if _, err := enter(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled admission: %v", err)
		}
	}

	if got := gate.Snapshot(); got != (Snapshot{State: Running}) {
		t.Fatalf("cancel leaked a reservation: %+v", got)
	}
}

func TestWaitRequiresStop(t *testing.T) {
	t.Parallel()

	var gate Gate
	if err := gate.Wait(t.Context()); !errors.Is(err, ErrNotStopped) {
		t.Fatalf("waiting while new work is allowed: %v", err)
	}
}
