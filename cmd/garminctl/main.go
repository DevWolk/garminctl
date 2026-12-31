// Command garminctl manages Garmin watches over USB and syncs with Garmin Connect.
package main

import (
	"fmt"
	"os"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/app/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

// A build sets the version: -ldflags "-X main.version=v1.2.3". The program of a
// release archive also gets updatePublicKey, the base64 key that releases are signed
// with; without it a program cannot update itself.
var (
	version         = "dev"
	updatePublicKey string
)

func main() {
	err := cli.Run(app.ThisComputer(), version, updatePublicKey, os.Args[1:], os.Stdout, os.Stderr)

	code := clix.ExitCode(err)
	if code != 0 {
		fmt.Fprintln(os.Stderr, "error:", err)
	}

	os.Exit(code)
}
