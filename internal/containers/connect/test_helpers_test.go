package connect

import (
	"context"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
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

	return StatusAction{cloudFor: func(*watchsession.Session) *Cloud { return cloud }, watch: manager}.Run(t.Context(), false)
}

func quiet(string) {}

func closeOwner(t *testing.T, manager *watchsession.Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := manager.Close(ctx); err != nil {
		t.Error(err)
	}
}
