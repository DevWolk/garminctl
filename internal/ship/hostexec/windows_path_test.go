package hostexec

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWindowsPathAsksWSL(t *testing.T) { //nolint:paralleltest // replaces the PATH of the process
	want := "/mnt/d/fixture"

	if runtime.GOOS != "windows" {
		tools := t.TempDir()
		if err := os.WriteFile(filepath.Join(tools, "wslpath"), []byte("#!/bin/sh\necho \"$1 D:$2\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}

		t.Setenv("PATH", tools)

		want = "-w D:/mnt/d/fixture"
	}

	if got, err := WindowsPath(t.Context(), "/mnt/d/fixture"); err != nil || got != want {
		t.Fatalf("path = %q, %v; want %q", got, err, want)
	}
}
