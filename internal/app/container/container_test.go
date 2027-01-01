package container

import (
	"context"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// newTestRuntime owns no watch.
func newTestRuntime(t *testing.T) *process.Runtime {
	t.Helper()

	runtime := process.New(t.Context(), nil, t.TempDir())

	t.Cleanup(func() {
		if err := runtime.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	return runtime
}

func newTestHost(t *testing.T) Host {
	t.Helper()

	return Host{
		Account:   func() *gc.Client { return gc.New(t.TempDir() + "/account.json") },
		Cache:     t.TempDir(),
		Transport: testdump.Offline{},
	}
}

// A command line builds its services on demand and would meet a missing one only
// in the command that needs it, so this builds them all.
func TestEveryServiceOfACommandLineBuilds(t *testing.T) {
	t.Parallel()

	if _, err := di.New(commandModules(newTestRuntime(t), newTestHost(t), Command{})...); err != nil {
		t.Fatal(err)
	}
}

func TestACommandOpensTheAccountOnlyWhenItNeedsIt(t *testing.T) {
	t.Parallel()

	opened := 0
	host := newTestHost(t)
	host.Account = func() *gc.Client { opened++; return gc.New(t.TempDir() + "/account.json") }

	services, err := NewCommand(newTestRuntime(t), host, Command{})
	if err != nil {
		t.Fatal(err)
	}

	for name, build := range map[string]func() error{
		"application": func() error { _, err := di.Get[application.Actions](services); return err },
		"activities":  func() error { _, err := di.Get[activities.Actions](services); return err },
		"workouts":    func() error { _, err := di.Get[workouts.Actions](services); return err },
		"cloud":       func() error { _, err := di.Get[connect.Actions](services); return err },
	} {
		if err := build(); err != nil || opened != 0 {
			t.Fatalf("%s command: account opened %d times, error=%v", name, opened, err)
		}
	}

	cloud, err := di.Get[connect.Actions](services)
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if account := cloud.Account.Run(); account.SignedIn || opened != 1 {
			t.Fatalf("account=%+v opened %d times", account, opened)
		}
	}
}

func TestAServerOffersNoInstallation(t *testing.T) {
	t.Parallel()

	services, err := NewServer(newTestRuntime(t), newTestHost(t))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := di.Get[application.Actions](services); err == nil || !strings.Contains(err.Error(), "application.Actions") {
		t.Fatalf("application actions in a server=%v", err)
	}
}

func TestCloudsOfOneRuntimeShareItsDeliveries(t *testing.T) {
	t.Parallel()

	deliveries := func(runtime *process.Runtime) any {
		services, err := NewServer(runtime, newTestHost(t))
		if err != nil {
			t.Fatal(err)
		}

		config, err := di.Get[connect.Config](services)
		if err != nil {
			t.Fatal(err)
		}

		return config.Deliveries
	}

	first, second := newTestRuntime(t), newTestRuntime(t)
	if deliveries(first) != any(first.Deliveries()) {
		t.Fatal("the clouds of a runtime do not use its deliveries")
	}

	if deliveries(first) == deliveries(second) {
		t.Fatal("two runtimes share deliveries")
	}
}
