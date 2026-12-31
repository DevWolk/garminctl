package watch

import (
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// The context of a job ends a moment after its connection, so every step names
// the connection too.
func TestEveryStepOfABackupNamesItsConnection(t *testing.T) {
	t.Parallel()

	dev, _ := testdump.Watch(t)
	manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return dev, nil })
	t.Cleanup(manager.Drop)

	epoch, err := manager.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	steps := stepwise{watch: manager, epoch: epoch}
	if _, err := steps.List(t.Context(), "GARMIN"); err != nil {
		t.Fatal(err)
	}

	manager.Drop()

	_, listed := steps.List(t.Context(), "GARMIN")

	_, read := steps.ReadFile(t.Context(), watchsession.PathDeviceXML)
	if !errors.Is(listed, watchsession.ErrSessionChanged) || !errors.Is(read, watchsession.ErrSessionChanged) {
		t.Fatalf("list = %v, read = %v", listed, read)
	}
}
