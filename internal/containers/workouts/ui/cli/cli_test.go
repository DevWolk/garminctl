package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// delivery is what Garmin Connect has for the watch, and how delivering it ends.
type delivery struct {
	pulled []workouts.PulledFile
	err    error
}

func (delivery) DeviceXML(context.Context) (*deviceinfo.DeviceXML, error) {
	return &deviceinfo.DeviceXML{UnitID: 1}, nil
}

func (d delivery) PullQueued(context.Context) ([]workouts.PulledFile, error) { return d.pulled, d.err }

func TestSendPrintsWhatWasWrittenBeforeTheWatchWasUnplugged(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	t.Cleanup(watch.Drop)

	broken := delivery{pulled: []workouts.PulledFile{{Path: "GARMIN/NewFiles/1.FIT"}, {Error: "watch disconnected"}}, err: device.ErrDisconnected}

	var out bytes.Buffer

	commands := &Commands{
		Out:     clix.NewPrinter(&out),
		Manager: watch,
		Actions: workouts.New(testdump.WorkoutClient(t, ""), func(*watchsession.Session) workouts.Delivery { return broken }),
	}

	err := clix.Dispatch(t.Context(), "garminctl", Table(), commands, []string{"workouts", "send", "42"}, clix.NewPrinter(&out))
	if !errors.Is(err, device.ErrDisconnected) || out.String() != "written to the watch: GARMIN/NewFiles/1.FIT\ndelivery failed: watch disconnected\n" {
		t.Fatalf("error=%v output=%s", err, &out)
	}
}
