package gc

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The subprocess limit forces a genuine partial file write without changing
// process-wide resource limits in the parent test runner.
func TestStorePartialWritePreservesPreviousSession(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "session.json")
	if err := New(path).saveSession(testSession(oldTestEmail)); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestStoreWriteLimitHelper$")

	cmd.Env = append(os.Environ(), "GARMINCTL_TEST_WRITE_LIMIT="+path)

	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write-limit helper: %v\n%s", err, output)
	}

	assertSessionFile(t, path, oldTestEmail)
	assertNoStoreTemps(t, path)
}

func TestStoreWriteLimitHelper(t *testing.T) { //nolint:paralleltest // isolated helper changes process-wide resource limits
	path := os.Getenv("GARMINCTL_TEST_WRITE_LIMIT")
	if path == "" {
		t.Skip("only run in the write-limit subprocess")
	}

	limitSessionWrite(t)

	c := New(path)
	if err := c.saveSession(testSession(strings.Repeat("x", 1024))); err == nil {
		t.Fatal("save ignored the partial-write error")
	}

	if c.Email() != oldTestEmail {
		t.Fatal("failed partial write replaced the in-memory account")
	}
}

func limitSessionWrite(t *testing.T) {
	t.Helper()
	signal.Ignore(syscall.SIGXFSZ)

	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}

	small := limit
	small.Cur = 128

	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &small); err != nil {
		t.Fatal(err)
	}

	// A coverage run writes a file of its own when the process ends.
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Error(err)
		}
	})
}
