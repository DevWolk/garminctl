package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/di"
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
	services := testServices(t, watch, testdump.ConnectClient(t, ""))

	lease, err := watch.Manager().Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		if _, err := (connect.PullTask{}).Run(lease.Context(), resolve[connect.CloudFor](t, services)(lease.Session()), nil); err != nil {
			t.Fatalf("bounded pull %d: %v", i, err)
		}
	}

	epoch := lease.Epoch()
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}

	if _, err := (connect.PullTask{}).Run(t.Context(), resolve[connect.JobFor](t, services)(epoch), nil); err != nil {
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

// testServices builds the features over runtime and the given account.
func testServices(t *testing.T, runtime *process.Runtime, account *gc.Client) *di.Container {
	t.Helper()

	host := host()
	host.Account = func() *gc.Client { return account }

	services, err := container.NewServer(runtime, host)
	if err != nil {
		t.Fatal(err)
	}

	return services
}

func resolve[T any](t *testing.T, services *di.Container) T {
	t.Helper()

	service, err := di.Get[T](services)
	if err != nil {
		t.Fatal(err)
	}

	return service
}
