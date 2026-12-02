package contracts

import (
	"fmt"
	"os"
	"testing"
)

// TestMain gives the package its own cache directory, so applied settings
// plans and snapshots never reach the user's cache.
func TestMain(m *testing.M) {
	cache, err := os.MkdirTemp("", "garminctl-contract-cache-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, name := range []string{"XDG_CACHE_HOME", "LOCALAPPDATA"} {
		if err := os.Setenv(name, cache); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	code := m.Run()

	if err := os.RemoveAll(cache); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}

	os.Exit(code)
}
