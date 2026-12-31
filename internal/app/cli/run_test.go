package cli

import (
	"io"

	"github.com/DevWolk/garminctl/internal/app"
)

// run is Run for a development build. The folders of the user are temporary ones, see
// TestMain.
func run(args []string, stdout, stderr io.Writer) error {
	return Run(app.ThisComputer(), "dev", "", args, stdout, stderr)
}
