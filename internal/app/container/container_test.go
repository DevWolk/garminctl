package container

import (
	"context"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// newTestRuntime owns no watch.
func newTestRuntime(t *testing.T) *process.Runtime {
	t.Helper()

	runtime := process.New(t.Context(), nil)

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
		Account:      func() *gc.Client { return gc.New(t.TempDir() + "/account.json") },
		Snapshots:    &settings.SnapshotStore{Dir: t.TempDir()},
		ForgetCopies: func(context.Context) error { return nil },
	}
}

// A command line builds its services on demand and would meet a missing one only
// in the command that needs it, so this builds them all.
func TestEveryServiceOfACommandLineBuilds(t *testing.T) {
	t.Parallel()

	command := Command{Output: clix.Output{}, Application: func() application.Ports { return application.Ports{} }}
	if _, err := di.New(commandModules(newTestRuntime(t), newTestHost(t), command)...); err != nil {
		t.Fatal(err)
	}
}

func TestACommandOpensTheAccountOnlyWhenItNeedsIt(t *testing.T) {
	t.Parallel()

	opened := 0
	host := newTestHost(t)
	host.Account = func() *gc.Client { opened++; return gc.New(t.TempDir() + "/account.json") }

	services, err := NewCommand(newTestRuntime(t), host, Command{Application: func() application.Ports { return application.Ports{} }})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := di.Get[application.Actions](services); err != nil || opened != 0 {
		t.Fatalf("application command: account opened %d times, error=%v", opened, err)
	}

	for range 2 {
		if _, err := di.Get[connect.Actions](services); err != nil || opened != 1 {
			t.Fatalf("cloud command: account opened %d times, error=%v", opened, err)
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

func TestCloudsOfOneRuntimeShareItsMessageClaims(t *testing.T) {
	t.Parallel()

	claims := func(runtime *process.Runtime) any {
		services, err := NewServer(runtime, newTestHost(t))
		if err != nil {
			t.Fatal(err)
		}

		config, err := di.Get[connect.Config](services)
		if err != nil {
			t.Fatal(err)
		}

		return config.Claims
	}

	first, second := newTestRuntime(t), newTestRuntime(t)
	if claims(first) != any(first.MessageClaims()) {
		t.Fatal("the clouds of a runtime do not use its message claims")
	}

	if claims(first) == claims(second) {
		t.Fatal("two runtimes share message claims")
	}
}
