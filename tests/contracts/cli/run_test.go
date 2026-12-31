package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	appcli "github.com/DevWolk/garminctl/internal/app/cli"
	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	rootFlag           = "-root"
	musicAddSubcommand = "add"
)

// run is the garminctl command line of a development build.
func run(host container.Host, args []string, stdout, stderr io.Writer) error {
	return appcli.Run(host, "dev", "", args, stdout, stderr)
}

// testHost is a computer of its own for one test: nobody is signed in, the cache is
// empty and no service answers.
func testHost(t *testing.T) container.Host {
	t.Helper()

	return signedInHost(t, gc.New(filepath.Join(t.TempDir(), "account.json")))
}

// signedInHost is a testHost with the account of client.
func signedInHost(t *testing.T, client *gc.Client) container.Host {
	t.Helper()

	return container.Host{Account: func() *gc.Client { return client }, Cache: t.TempDir(), Transport: testdump.Offline{}}
}

func exitCode(err error) int { return clix.ExitCode(err) }

// missingFolder is how the error of a -root that does not exist starts.
func missingFolder(path string) string {
	_, err := os.Stat(path)

	return err.Error()
}
