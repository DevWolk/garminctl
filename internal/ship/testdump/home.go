package testdump

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
)

// Run runs the tests of a package with user directories of their own, so none of
// them reaches the cache or the account file of whoever runs it, and without a way
// to other computers. It returns the exit code for TestMain, which is not zero
// either when the tests left a goroutine behind that nothing can wake any more.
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

	http.DefaultTransport = &http.Transport{DialContext: dialLocal}

	code := m.Run()

	if stacks := leakedGoroutines(); code == 0 && stacks != "" {
		fmt.Fprintln(os.Stderr, stacks)

		return 1
	}

	return code
}

// dialLocal makes a test that forgot its fixture fail instead of asking a real
// service.
func dialLocal(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	if host != "localhost" && !net.ParseIP(host).IsLoopback() {
		return nil, fmt.Errorf("a test asks for %s", address)
	}

	return new(net.Dialer).DialContext(ctx, network, address)
}

// leakedGoroutines returns the stacks of the goroutines that wait for something
// no other code can reach, or nothing.
func leakedGoroutines() string {
	var stacks strings.Builder

	leaks := pprof.Lookup("goroutineleak")
	if err := leaks.WriteTo(&stacks, 1); err != nil {
		return err.Error()
	}

	if leaks.Count() == 0 {
		return ""
	}

	return stacks.String()
}
