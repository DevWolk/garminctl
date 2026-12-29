package cli

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/DevWolk/garminctl/internal/app"
	applicationcli "github.com/DevWolk/garminctl/internal/containers/application/ui/cli"
	appscli "github.com/DevWolk/garminctl/internal/containers/apps/ui/cli"
	connectcli "github.com/DevWolk/garminctl/internal/containers/connect/ui/cli"
	healthcli "github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	musiccli "github.com/DevWolk/garminctl/internal/containers/music/ui/cli"
	navigationcli "github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	settingscli "github.com/DevWolk/garminctl/internal/containers/settings/ui/cli"
	storecli "github.com/DevWolk/garminctl/internal/containers/store/ui/cli"
	updatescli "github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	upkeepcli "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/cli"
	watchcli "github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	workoutscli "github.com/DevWolk/garminctl/internal/containers/workouts/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/di"
)

// featureCommands look up every type the command tables name.
var featureCommands = []func(*di.Container) error{
	lookup[*applicationcli.Command],
	lookup[*appscli.Commands],
	lookup[*connectcli.Command],
	lookup[*healthcli.Command],
	lookup[*musiccli.Command],
	lookup[*navigationcli.Command],
	lookup[*settingscli.Command],
	lookup[*storecli.Command],
	lookup[*updatescli.Command],
	lookup[*upkeepcli.Command],
	lookup[*watchcli.Commands],
	lookup[*workoutscli.Command],
}

func lookup[T any](services *di.Container) error {
	_, err := di.Get[T](services)

	return err
}

// A command finds its feature by type when it runs, so one that no provider
// registers compiles and fails only for the user.
func TestEveryCommandFindsItsFeature(t *testing.T) {
	t.Parallel()

	runtime := app.NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return nil, errors.New("no watch") })

	t.Cleanup(func() {
		if err := runtime.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	c := &cli{out: clix.NewPrinter(io.Discard), errOut: clix.NewPrinter(io.Discard)}
	if err := c.bind(runtime); err != nil {
		t.Fatal(err)
	}

	for _, find := range featureCommands {
		if err := find(c.services); err != nil {
			t.Error(err)
		}
	}
}

// In an empty graph a command stops at the lookup, and its error names the type.
func TestFeatureCommandsNameEveryTypeOfTheTables(t *testing.T) {
	t.Parallel()

	empty, err := di.New()
	if err != nil {
		t.Fatal(err)
	}

	listed := map[string]bool{}
	for _, find := range featureCommands {
		listed[find(empty).Error()] = true
	}

	c := &cli{services: empty}
	missing := map[string]error{}

	for name, run := range c.sessionCommands() {
		missing[name] = run(t.Context(), nil, nil)
	}

	for name, run := range c.jobCommands() {
		missing[name+" (job)"] = run(t.Context(), nil)
	}

	for key, run := range c.watchFreeCommands() {
		missing[key[0]+" "+key[1]+" (no watch)"] = run(t.Context(), nil)
	}

	for name, err := range missing {
		if err == nil || !listed[err.Error()] {
			t.Errorf("command %q is not in featureCommands: %v", name, err)
		}
	}
}
