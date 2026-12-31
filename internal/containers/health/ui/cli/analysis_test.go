package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const unreadableActivity = "UNREAD.FIT"

// unreadableDevice cannot read one activity file, so it is never decoded.
type unreadableDevice struct{ device.Device }

func (d unreadableDevice) Read(ctx context.Context, p string) ([]byte, error) {
	if strings.HasSuffix(p, unreadableActivity) {
		return nil, errors.New("synthetic read failure")
	}

	return d.Device.Read(ctx, p)
}

func TestAnalysesPrintWhatTheyCouldNotUse(t *testing.T) { //nolint:paralleltest // the activity cache lies in the user's cache folder
	testdump.HealthEnvironment(t)

	root := testdump.HealthRoot(t)
	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", unreadableActivity), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) {
		dev, err := device.NewDirFS(root)
		return unreadableDevice{dev}, err
	})
	t.Cleanup(watch.Drop)

	noAccount := func(*watchsession.Session) health.AccountAccess {
		return health.AccountAccess{Client: testdump.HealthClient(t, "connect error")}
	}
	actions := health.New(fit.MustProfile(), health.NewActivityCoordinator(t.Context(), watch, fit.MustProfile()), noAccount, true, nil)

	for name, args := range map[string][]string{ //nolint:paralleltest // cases share the activity cache
		"history":  nil,
		"similar":  {testdump.HealthActivity},
		"volume":   nil,
		"load":     {"-rest", "50", "-max", "180"},
		"strength": nil,
	} {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer

			c := &Commands{Out: clix.NewPrinter(&out), ErrOut: clix.NewPrinter(&errOut), Actions: actions}
			if err := clix.Dispatch(t.Context(), "garminctl", Table(), c, append([]string{"analyze", name, "-connect"}, args...), c.ErrOut); err != nil {
				t.Fatal(err)
			}

			if !strings.HasSuffix(out.String(), "1 watch files still being decoded; run again for the rest\n") || !strings.HasPrefix(errOut.String(), "warning: Garmin Connect: ") {
				t.Fatalf("output:\n%s\ndiagnostics: %s", &out, &errOut)
			}
		})
	}
}
