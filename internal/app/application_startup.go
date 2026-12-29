package app

import (
	"os"

	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

// ApplicationStartupNotice consumes the private restart ticket before any children start.
// A window the user opened has no ticket and gets nil, which reports nothing.
func ApplicationStartupNotice(version string) (*updatetransport.StartupNotice, error) {
	encoded := os.Getenv(updatetransport.StartupEnvironment)
	if err := os.Unsetenv(updatetransport.StartupEnvironment); err != nil {
		return nil, err
	}

	return updatetransport.NewStartupNotice(applicationInstallCache(), encoded, version)
}
