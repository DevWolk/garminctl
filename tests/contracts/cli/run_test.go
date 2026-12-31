package cli

import (
	"io"
	"os"

	"github.com/DevWolk/garminctl/internal/app"
	appcli "github.com/DevWolk/garminctl/internal/app/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
)

const (
	rootFlag           = "-root"
	musicAddSubcommand = "add"
)

// run is the garminctl command line of a development build.
func run(args []string, stdout, stderr io.Writer) error {
	return appcli.Run(app.ThisComputer(), "dev", "", args, stdout, stderr)
}

func exitCode(err error) int { return clix.ExitCode(err) }

// missingFolder is how the error of a -root that does not exist starts.
func missingFolder(path string) string {
	_, err := os.Stat(path)

	return err.Error()
}
