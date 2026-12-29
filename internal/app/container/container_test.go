package container

import (
	"context"
	"strings"
	"testing"

	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/gc"
)

// newTestContainer builds the features over a runtime that opens no watch.
func newTestContainer(t *testing.T) (do.Injector, *process.Runtime) {
	t.Helper()

	runtime := process.New(t.Context(), nil)

	t.Cleanup(func() {
		if err := runtime.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	return New(runtime, Host{
		Account:      func() *gc.Client { return gc.New(t.TempDir() + "/account.json") },
		ForgetCopies: func(context.Context) error { return nil },
		Application:  func() application.Ports { return application.Ports{} },
	}), runtime
}

// A provider that asks for something nobody registered fails only when it is
// resolved, so this resolves every one of them.
func TestEveryServiceResolves(t *testing.T) {
	t.Parallel()

	services, _ := newTestContainer(t)

	provided := services.ListProvidedServices()
	if len(provided) == 0 {
		t.Fatal("the container is empty")
	}

	for _, description := range provided {
		if _, err := do.InvokeNamed[any](services, description.Service); err != nil {
			t.Errorf("%s: %v", description.Service, err)
		}
	}

	// Adapters names each feature by hand.
	adapters := 0

	for _, description := range provided {
		if strings.HasSuffix(description.Service, "/ui/mcp.Tools") {
			adapters++
		}
	}

	if routes, tools := Adapters(services); len(routes) != adapters || len(tools) != adapters {
		t.Errorf("%d HTTP and %d MCP adapters of %d features", len(routes), len(tools), adapters)
	}
}

func TestCloudsOfOneRuntimeShareItsMessageClaims(t *testing.T) {
	t.Parallel()

	first, runtime := newTestContainer(t)
	second, _ := newTestContainer(t)

	claims := do.MustInvoke[connect.Config](first).Claims
	if claims == nil || claims != runtime.MessageClaims() {
		t.Fatal("the clouds of a runtime do not use its message claims")
	}

	if do.MustInvoke[connect.Config](second).Claims == claims {
		t.Fatal("two runtimes share message claims")
	}
}
