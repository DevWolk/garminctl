package connect

import (
	"context"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// statusOf reads the status through the one cloud of a test, with dev as the open
// watch, or without a watch.
func statusOf(t *testing.T, cloud *Cloud, dev device.Device) *CloudStatus {
	t.Helper()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })
	t.Cleanup(manager.Drop)

	if dev != nil {
		if _, err := manager.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	return StatusAction{cloudFor: func(watchsession.ConnectionEpoch) *Cloud { return cloud }, watch: manager}.Run(t.Context(), watchsession.ConnectedWatch)
}

// connected opens dev as the watch of a test.
func connected(t *testing.T, dev device.Device) (*watchsession.Manager, watchsession.ConnectionEpoch) {
	t.Helper()

	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })
	t.Cleanup(manager.Drop)

	epoch, err := manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return manager, epoch
}

// cloudOn joins client with dev as the watch, with deliveries of its own unless config has some.
func cloudOn(t *testing.T, dev device.Device, client *gc.Client, config Config) *Cloud {
	t.Helper()

	if config.Deliveries == nil {
		config.Deliveries = NewDeliveries()
	}

	manager, epoch := connected(t, dev)

	return NewCloud(manager, epoch, client, config)
}

func quiet(string) {}

// firstFile is the address of the file of settingsMessage(1).
const firstFile = "/1.fit"

func languageChange() map[string]any { return map[string]any{"language": 2} }

func closeOwner(t *testing.T, manager *watchsession.Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), testdump.Patience)
	defer cancel()

	if err := manager.Close(ctx); err != nil {
		t.Error(err)
	}
}
