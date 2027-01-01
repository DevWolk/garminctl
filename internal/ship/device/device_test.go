package device

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"testing/synctest"
	"time"
)

type ctxKey struct{}

func TestDetachedOutlivesCallerButStaysBounded(t *testing.T) {
	t.Parallel()

	caller, cancel := context.WithCancel(context.WithValue(t.Context(), ctxKey{}, "kept"))

	ctx, stop, err := Detached(caller, 300<<20)
	if err != nil {
		t.Fatal(err)
	}

	defer stop()

	cancel()

	if ctx.Err() != nil {
		t.Fatal("caller cancellation reached the detached context")
	}

	if ctx.Value(ctxKey{}) != "kept" {
		t.Fatal("detached context lost the caller's values")
	}

	deadline, ok := ctx.Deadline()
	if want := TransferTimeout(300 << 20); !ok || time.Until(deadline) > want || time.Until(deadline) < want-time.Minute {
		t.Fatalf("deadline in %v, want about %v", time.Until(deadline), want)
	}

	if _, _, err := Detached(caller, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("a caller who has left = %v", err)
	}
}

func TestLingeringOutlivesACancelledCallerForTheGrace(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		caller, cancel := context.WithCancel(context.WithValue(t.Context(), ctxKey{}, "kept"))
		ctx, stop := Lingering(caller)

		defer stop()

		if ctx.Value(ctxKey{}) != "kept" {
			t.Fatal("lingering context lost the caller's values")
		}

		cancel()
		synctest.Sleep(CancelGrace - time.Nanosecond)

		if ctx.Err() != nil {
			t.Fatal("caller cancellation reached the request before the grace ended")
		}

		synctest.Sleep(time.Nanosecond)

		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("after the grace: %v", ctx.Err())
		}
	})
}

func TestLingeringKeepsTheCallersDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		caller, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		ctx, stop := Lingering(caller)
		defer stop()

		synctest.Sleep(time.Second)

		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("at the caller's deadline: %v", ctx.Err())
		}
	})
}

func TestTransferTimeoutScalesWithSize(t *testing.T) {
	t.Parallel()

	if got := TransferTimeout(-1); got != 2*time.Minute {
		t.Fatalf("negative size = %v", got)
	}

	if got := TransferTimeout(300 << 20); got != 2*time.Minute+1200*time.Second {
		t.Fatalf("300 MiB = %v", got)
	}
}

func TestAFailureNamesItsFileOnce(t *testing.T) {
	t.Parallel()

	byTransport := Named("read", "GARMIN/Text", ErrNotFound)

	for want, err := range map[string]error{
		"read GARMIN/Text: not found":                                          Named("read", "GARMIN/Text/a.txt", byTransport),
		"read GARMIN/a.txt: not found":                                         Named("read", "GARMIN/a.txt", ErrNotFound),
		"list GARMIN: watch disconnected":                                      Named("list", "GARMIN", ErrDisconnected),
		"read GARMIN/a.txt: watch disconnected: write |1: file already closed": Named("read", "GARMIN/a.txt", fmt.Errorf("%w: %w", ErrDisconnected, &fs.PathError{Op: "write", Path: "|1", Err: fs.ErrClosed})),
	} {
		if err.Error() != want || !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDisconnected) {
			t.Errorf("%v, want %s", err, want)
		}
	}
}

func TestLostTellsAGoneWatchFromAnUnreadableFile(t *testing.T) {
	t.Parallel()

	gone, leave := context.WithCancel(t.Context())
	leave()

	unreadable := errors.New("unreadable")
	unplugged := fmt.Errorf("%w: unplugged", ErrDisconnected)

	if err := errors.Join(Lost(t.Context(), nil), Lost(t.Context(), unreadable), Lost(t.Context(), ErrNotFound)); err != nil {
		t.Fatalf("a failure of one file = %v", err)
	}

	if err := Lost(t.Context(), unplugged); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("unplugged = %v", err)
	}

	// A lease can end while the job that took it goes on.
	if err := Lost(t.Context(), context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled read = %v", err)
	}

	if err := Lost(gone, unreadable); !errors.Is(err, context.Canceled) || !errors.Is(err, unreadable) {
		t.Fatalf("the caller left = %v", err)
	}

	if err := Lost(gone, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("the caller left after a read = %v", err)
	}

	// The end of its connection cancels a job, which is no interruption.
	job, end := context.WithCancelCause(t.Context())
	end(unplugged)

	if err := Lost(job, nil); !errors.Is(err, ErrDisconnected) || errors.Is(err, context.Canceled) {
		t.Fatalf("the connection of the job ended = %v", err)
	}

	for _, ended := range []context.Context{gone, job} {
		if reason := context.Cause(ended); Lost(ended, fmt.Errorf("read: %w", reason)).Error() != "read: "+reason.Error() {
			t.Fatalf("a reason that the read names already = %v", Lost(ended, fmt.Errorf("read: %w", reason)))
		}
	}
}
