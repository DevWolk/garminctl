package cli

import (
	"os"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestMain(m *testing.M) {
	time.Local = time.UTC // the pinned answers hold local times

	os.Exit(testdump.Run(m))
}
