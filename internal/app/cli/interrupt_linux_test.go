package cli

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestSecondInterruptEndsTheProgram(t *testing.T) {
	t.Parallel()

	const child = "GARMINCTL_TEST_INTERRUPT"

	if os.Getenv(child) != "" {
		os.Exit(interruptMyself())
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSecondInterruptEndsTheProgram$") //nolint:gosec // this test executable.

	cmd.Env = append(os.Environ(), child+"=1")

	exit, ok := errors.AsType[*exec.ExitError](cmd.Run())
	if !ok {
		t.Fatal("the program outlived two interrupts")
	}

	if status, ok := exit.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGINT {
		t.Fatalf("the program ended with %v", exit)
	}
}

// interruptMyself returns only when the interrupts did not do their work: 3 when
// the first one did not end the context, 0 when the next ones did not end the
// process.
func interruptMyself() int {
	ctx, stop := untilInterrupted()
	defer stop()

	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)

	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		return 3
	}

	// The handler goes away a moment after the context has ended.
	for range 500 {
		_ = syscall.Kill(os.Getpid(), syscall.SIGINT)

		time.Sleep(10 * time.Millisecond)
	}

	return 0
}
