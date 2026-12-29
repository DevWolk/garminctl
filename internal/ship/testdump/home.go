package testdump

import (
	"fmt"
	"os"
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

	for _, name := range []string{"XDG_CACHE_HOME", "LOCALAPPDATA", "XDG_CONFIG_HOME", "APPDATA"} {
		if err := os.Setenv(name, home); err != nil {
			fmt.Fprintln(os.Stderr, err)

			return 1
		}
	}

	return m.Run()
}
