package hostfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileReplacesTheWholeFile(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "new", "folder")
	path, link := filepath.Join(dir, "state.json"), filepath.Join(dir, "link")

	if err := WriteFile(path, []byte("old and longer")); err != nil {
		t.Fatal(err)
	}

	// A second name of the old file shows whether it was written over.
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}

	if err := WriteFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{path: "new", link: "old and longer"} {
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}

	if runtime.GOOS == "windows" {
		return // the tests of the account store check the access list
	}

	for name, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s = %v, %v; want %o", name, info.Mode(), err, want)
		}
	}
}

func TestWriteFileFailureLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	if err := os.MkdirAll(filepath.Join(path, "kept"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := WriteFile(path, []byte("new")); err == nil {
		t.Fatal("a file took the place of a folder")
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
}
