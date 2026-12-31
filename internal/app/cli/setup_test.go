package cli

import (
	"os"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// ssoURL is set for a child of TestCloudMFAAcrossProcesses, which gets a home from it.
const ssoURL = "GARMINCTL_TEST_SSO_URL"

func TestMain(m *testing.M) {
	if os.Getenv(ssoURL) != "" {
		os.Exit(m.Run())
	}

	os.Exit(testdump.Run(m))
}
