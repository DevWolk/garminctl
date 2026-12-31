package hostfile

import (
	"errors"
	"os"
	"path/filepath"
)

// WriteFile puts data into a file that only its owner can read, and creates the
// folder when there is none. A failure or a crash leaves the previous file.
func WriteFile(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".garminctl-*.tmp")
	if err != nil {
		return err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()

	if err := errors.Join(fill(f, data), f.Close()); err != nil {
		return err
	}

	return Replace(f.Name(), path)
}

func fill(f *os.File, data []byte) error {
	if err := Protect(f.Name(), false); err != nil {
		return err
	}

	if _, err := f.Write(data); err != nil {
		return err
	}

	return f.Sync()
}
