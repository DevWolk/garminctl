package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samber/do/v2"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestSessionAndJobCloudsDeliverQueuedMessageOnce(t *testing.T) {
	t.Parallel()

	root := testdump.ConnectRoot(t)
	watch := NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

	t.Cleanup(func() {
		if err := watch.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	// The fake Connect lists the message as new on every request, as a listing
	// taken before another pull's acknowledgement would.
	services := testContainer(watch, testdump.ConnectClient(t, ""))

	lease, err := watch.Manager().Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		if _, err := do.MustInvoke[connect.CloudFor](services)(lease.Session()).Pull(lease.Context(), nil); err != nil {
			t.Fatalf("bounded pull %d: %v", i, err)
		}
	}

	epoch := lease.Epoch()
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}

	if _, err := do.MustInvoke[connect.JobFor](services)(epoch).Pull(t.Context(), nil); err != nil {
		t.Fatalf("job pull: %v", err)
	}

	written, err := os.ReadDir(filepath.Join(root, "GARMIN", "NewFiles"))
	if err != nil {
		t.Fatal(err)
	}

	if len(written) != 1 {
		t.Fatalf("queued message written %d times", len(written))
	}
}

// testContainer builds the features over runtime and the given account.
func testContainer(runtime *process.Runtime, account *gc.Client) do.Injector {
	return container.New(runtime, container.Host{Account: func() *gc.Client { return account }, ForgetCopies: func(context.Context) error { return nil }})
}
