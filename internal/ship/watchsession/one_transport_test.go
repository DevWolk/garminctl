package watchsession

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// countedDevice is open from its opening until its Close returns.
type countedDevice struct {
	leaseDevice

	open *atomic.Int32
}

func (d *countedDevice) Close() error {
	defer d.open.Add(-1)

	return d.leaseDevice.Close()
}

// Two transports on one watch disturb each other. A disconnect and the next use
// meet here at the same moment.
func TestOnlyOneTransportIsOpen(t *testing.T) {
	t.Parallel()

	const rounds = 20000

	var open, twice atomic.Int32

	manager := NewManager(func(context.Context) (device.Device, error) {
		if open.Add(1) > 1 {
			twice.Add(1)
		}

		return &countedDevice{open: &open}, nil
	})

	for range rounds {
		if _, err := manager.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}

		var pair sync.WaitGroup

		pair.Go(manager.Drop)
		pair.Go(func() { _, _ = manager.Use(t.Context(), readOnce) })
		pair.Wait()
	}

	closeManager(t, manager)

	if twice.Load() != 0 || open.Load() != 0 {
		t.Fatalf("%d transports were opened beside another one, %d are open at the end", twice.Load(), open.Load())
	}
}
