package gc

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

func prepareStoreDir(path string) error {
	if path == "" {
		return errors.New("garmin connect config path is unavailable; configure the user config directory")
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- local caller-selected account directory, never a watch or HTTP path
		return fmt.Errorf("create Garmin Connect config directory: %w", err)
	}

	if err := hostfile.Protect(dir, true); err != nil {
		return fmt.Errorf("protect Garmin Connect config directory: %w", err)
	}

	return nil
}

func readStore(path string) ([]byte, error) {
	if err := prepareStoreDir(path); err != nil {
		return nil, err
	}

	if err := hostfile.Protect(path, false); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("protect Garmin Connect session: %w", err)
	}

	b, err := os.ReadFile(path) //nolint:gosec // the path is the caller-selected, protected account store
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return b, err
}

func loadSession(path string) (Session, error) {
	b, err := readStore(path)
	if err != nil {
		return Session{}, err
	}

	if b == nil {
		return Session{}, nil
	}

	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return Session{}, fmt.Errorf("read Garmin Connect session: %w", err)
	}

	return s, nil
}

// writeStore replaces the file. No caller may publish new in-memory credentials
// until this succeeds.
func writeStore(path string, data []byte) error {
	if err := prepareStoreDir(path); err != nil {
		return err
	}

	if err := hostfile.WriteFile(path, data); err != nil {
		return fmt.Errorf("save Garmin Connect session: %w", err)
	}

	return nil
}
