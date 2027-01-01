package apps

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

// BackupDir is the folder on this computer for the copies made before a change.
type BackupDir string

// registry publishes a verified private snapshot of OUT.BIN and of the
// pending IN.BIN a change builds on, so a lost queue can be restored. Each
// snapshot owns a unique directory, so rapid changes never replace a prior
// recovery copy. It returns the OUT.BIN copy.
func (d BackupDir) registry(out, pending []byte) (backup string, err error) {
	files := map[string][]byte{"OUT.BIN": out}
	if pending != nil {
		files["IN.BIN"] = pending
	}

	dir, err := d.save("OUT.BIN", files)
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "OUT.BIN"), nil
}

// saveSettings publishes a verified private snapshot of an app's .SET file
// before it is rewritten, since the watch replaces the file in place.
func (d BackupDir) saveSettings(name string, data []byte) (string, error) {
	dir, err := d.save(name, map[string][]byte{name: data})
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, name), nil
}

// save writes the files into a new protected directory of the folder and
// reads each one back. A failure removes only this snapshot.
func (d BackupDir) save(prefix string, files map[string][]byte) (dir string, err error) {
	for name := range files {
		if name != filepath.Base(name) || name == "." || name == ".." {
			return "", fmt.Errorf("invalid backup name %q", name)
		}
	}

	parent := string(d)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}

	if err := hostfile.Protect(parent, true); err != nil {
		return "", err
	}

	dir, err = os.MkdirTemp(parent, prefix+"-"+time.Now().Format("20060102-150405")+"-*")
	if err != nil {
		return "", err
	}

	defer func() {
		if err != nil {
			// Only this invocation's unique snapshot is removed on failure.
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()

	if err := hostfile.Protect(dir, true); err != nil {
		return "", err
	}

	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := hostfile.WriteFile(path, data); err != nil {
			return "", err
		}

		if err := verifyRegistryBackup(path, data); err != nil {
			return "", err
		}
	}

	return dir, nil
}

func verifyRegistryBackup(path string, data []byte) error {
	got, err := os.ReadFile(path) //nolint:gosec // locally generated protected backup path, never a device or request path
	if err != nil {
		return fmt.Errorf("read backup: %w", err)
	}

	if !bytes.Equal(got, data) {
		return fmt.Errorf("backup readback differs from %s", filepath.Base(path))
	}

	return nil
}
