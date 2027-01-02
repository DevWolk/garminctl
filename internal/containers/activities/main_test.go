package activities

import (
	"os"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestMain(m *testing.M) { os.Exit(testdump.Run(m)) }
