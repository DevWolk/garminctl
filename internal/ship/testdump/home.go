package testdump

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Run runs the tests of a package with user directories of their own, so none of
// them reaches the cache or the account file of whoever runs it. It returns the
// exit code for TestMain.
func Run(m *testing.M) int {
	home, err := os.MkdirTemp("", "garminctl-test-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	defer func() {
		if err := os.RemoveAll(home); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()

	// Separate folders, as for a user: a file written to the wrong one must be missing.
	for name, folder := range map[string]string{"XDG_CACHE_HOME": "cache", "LOCALAPPDATA": "cache", "XDG_CONFIG_HOME": "config", "APPDATA": "config", "HOME": "home"} {
		if err := os.Setenv(name, filepath.Join(home, folder)); err != nil {
			fmt.Fprintln(os.Stderr, err)

			return 1
		}
	}

	return m.Run()
}
