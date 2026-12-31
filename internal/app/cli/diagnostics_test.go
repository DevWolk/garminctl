package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestWatchDiagnosticDispatchRetainsUnsupportedErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		args    []string
		code    int
		message string
	}{
		{name: "hidden", args: []string{"hidden", "GARMIN"}, code: 1, message: "hidden requires the Windows MTP bridge"},
		{name: "raw operation", args: []string{"mtp", "1009"}, code: 1, message: "mtp requires the Windows MTP bridge"},
		{name: "hex before the watch", args: []string{"mtp", "not-hex"}, code: 2, message: "not-hex"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var out, diagnostics bytes.Buffer

			args := append([]string{rootFlag, testdump.Root(t)}, test.args...)

			err := run(args, &out, &diagnostics)
			if clix.ExitCode(err) != test.code || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("diagnostic error=%v exit=%d", err, clix.ExitCode(err))
			}
		})
	}
}
