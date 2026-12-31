package health

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func managedActivityTest(t *testing.T, count int) (*ActivityCoordinator, *activityBarrierDevice, []device.Entry) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dev, entries := activityTestDevice(t, count)
	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })
	decoder := NewActivityCoordinator(t.Context(), watch, fit.MustProfile())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()

		if err := decoder.Close(ctx); err != nil {
			t.Error(err)
		}

		if err := watch.Close(ctx); err != nil {
			t.Error(err)
		}
	})

	return decoder, dev, entries
}

func blockedActivityJob(t *testing.T, c *ActivityCoordinator, dev *activityBarrierDevice, entry device.Entry, gate <-chan struct{}) *activityDecodeJob {
	t.Helper()

	dev.gate, dev.blocked = gate, "GARMIN/Activity/"+entry.Name

	out, err := c.Activities(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}

	if out.Pending == 0 {
		t.Fatal("activity was not scheduled")
	}

	waitActivityBarrier(t, dev.entered)
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, job := range c.jobs {
		return job
	}

	t.Fatal("blocked decoder has no job owner")

	return nil
}

func activityJobError(t *testing.T, job *activityDecodeJob) error {
	t.Helper()

	select {
	case <-job.done:
		return job.err
	case <-time.After(5 * time.Second):
		t.Fatal("decoder did not stop")
	}

	return nil
}

func TestManagedActivitiesYieldBetweenFiles(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	c, dev, entries := managedActivityTest(t, 2)

	gate := make(chan struct{})
	defer close(gate)

	dev.trace = make(chan string, 3)
	job := blockedActivityJob(t, c, dev, entries[0], gate)
	done := make(chan error, 1)

	go func() {
		_, err := c.watch.Use(t.Context(), func(context.Context, *watchsession.Session) (any, error) {
			dev.trace <- "independent operation"
			return nil, nil
		})
		done <- err
	}()

	waitActivityOperations(t, c.watch, 2)

	gate <- struct{}{}

	awaitActivityResult(t, done)

	if err := activityJobError(t, job); err != nil {
		t.Fatal(err)
	}

	first, second, third := <-dev.trace, <-dev.trace, <-dev.trace
	if first != "GARMIN/Activity/"+entries[0].Name || second != "independent operation" || third != "GARMIN/Activity/"+entries[1].Name {
		t.Fatalf("operation did not run between file groups: %q %q %q", first, second, third)
	}

	if snapshot := c.watch.Gate().Snapshot(); snapshot.Jobs != 0 || snapshot.Operations != 0 {
		t.Fatalf("finished decoder leaked admission: %+v", snapshot)
	}
}

func waitActivityOperations(t *testing.T, watch *watchsession.Manager, want int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()

	for watch.Gate().Snapshot().Operations != want {
		select {
		case <-ctx.Done():
			t.Fatal("operation did not reserve its lease")
		case <-tick.C:
		}
	}
}

func TestManagedActivitiesWaiterCancellationKeepsJob(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	c, dev, entries := managedActivityTest(t, 1)

	gate := make(chan struct{})
	defer close(gate)

	job := blockedActivityJob(t, c, dev, entries[0], gate)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if _, err := c.Activities(ctx, true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter cancellation: %v", err)
	}

	if c.watch.Gate().Snapshot().Jobs != 1 {
		t.Fatal("waiter released decoder ownership")
	}

	gate <- struct{}{}

	if err := activityJobError(t, job); err != nil {
		t.Fatal(err)
	}

	out, err := c.Activities(t.Context(), true)
	if err != nil || out.Pending != 0 || len(out.Activities) != 1 {
		t.Fatalf("completed result: %+v, %v", out, err)
	}
}

func TestManagedActivitiesStopOnEpochChange(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	for name, named := range map[string]bool{"the read names no reason": false, "the read names it already": true} { //nolint:paralleltest // helper isolates process-wide cache environment
		t.Run(name, func(t *testing.T) {
			c, dev, entries := managedActivityTest(t, 1)
			if named {
				dev.reason = c.watch.EpochError(t.Context(), 0) // of a connection that never was
			}

			gate := make(chan struct{})
			defer close(gate)

			job := blockedActivityJob(t, c, dev, entries[0], gate)

			c.watch.Drop()

			err := activityJobError(t, job)
			if !errors.Is(err, device.ErrDisconnected) || strings.Count(err.Error(), watchsession.ErrSessionChanged.Error()) != 1 {
				t.Fatalf("changed epoch was not reported once: %v", err)
			}

			if c.watch.CurrentEpoch() != 0 {
				t.Fatal("decoder opened a replacement connection")
			}
		})
	}
}

func TestManagedActivitiesShutdownRetainsUnfinishedJob(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	c, dev, entries := managedActivityTest(t, 1)

	gate := make(chan struct{})
	defer close(gate)

	dev.ignoreCancel = true
	job := blockedActivityJob(t, c, dev, entries[0], gate)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	if err := c.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unfinished shutdown: %v", err)
	}

	if snapshot := c.watch.Gate().Snapshot(); snapshot.Jobs != 1 || snapshot.Operations != 1 {
		t.Fatalf("unfinished decoder ownership lost: %+v", snapshot)
	}

	gate <- struct{}{}

	if err := activityJobError(t, job); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled job: %v", err)
	}

	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if c.watch.Gate().Snapshot().Jobs != 0 {
		t.Fatal("shutdown leaked job ownership")
	}
}

func TestAnInterruptedJobKeepsTheFilesItFinished(t *testing.T) { //nolint:paralleltest // helper isolates process-wide cache environment
	c, dev, entries := managedActivityTest(t, 3)

	gate := make(chan struct{})
	defer close(gate)

	job := blockedActivityJob(t, c, dev, entries[2], gate)
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := activityJobError(t, job); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted job: %v", err)
	}

	scan, err := newActivityReader(c.profile, watchsession.New(dev)).scanActivities(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(scan.list.Activities) != 2 || scan.list.Pending != 1 {
		t.Fatalf("after the interruption: %+v", scan.list)
	}
}
