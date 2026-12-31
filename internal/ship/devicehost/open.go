// Package devicehost selects the host's watch transport without changing device policy.
package devicehost

import (
	"context"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/mtp"
	"github.com/DevWolk/garminctl/internal/ship/device/wpd"
)

// Host opens one watch for its owner: the folder root when it is set, otherwise
// the device id over WPD on Windows and WSL or native USB on Linux.
type Host struct {
	root, id string
	bridge   *wpd.Host
}

// New returns the host for root and id. Close it after the last Open.
func New(root, id string) *Host { return &Host{root: root, id: id, bridge: wpd.NewHost()} }

// Open connects to the watch.
func (h *Host) Open(ctx context.Context) (device.Device, error) {
	if h.root != "" {
		return device.NewDirFS(h.root)
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	if wpd.Available() {
		return h.bridge.Open(ctx, h.id)
	}

	return mtp.Open(ctx, h.id)
}

// Close ends what Open keeps between its attempts. It does not close a device.
func (h *Host) Close() error { return h.bridge.Close() }

// Devices lists the devices available through the host transport.
func Devices(ctx context.Context) ([]device.Info, error) {
	if wpd.Available() {
		return wpd.Devices(ctx)
	}

	return mtp.Devices(ctx)
}
