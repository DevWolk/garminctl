package wpd

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Host opens the watch, one call at a time. It keeps a bridge that found no
// watch for the next attempt: a program that waits for a watch asks every few
// seconds, and each new bridge is a new PowerShell that compiles its helper.
type Host struct {
	start func(context.Context) (*Bridge, error)

	mu     sync.Mutex
	idle   *Bridge
	closed bool
}

// NewHost returns a Host that keeps nothing yet.
func NewHost() *Host { return &Host{start: Start} }

// Open connects to the device with the given ID. An empty ID selects the
// first Garmin device and nothing else; see pick.
func (h *Host) Open(ctx context.Context, id string) (*Device, error) {
	b, err := h.bridge(ctx)
	if err != nil {
		return nil, err
	}

	list, err := b.devices(ctx)
	if err != nil {
		return nil, errors.Join(err, b.Close())
	}

	info, err := pick(list, id)
	if err != nil {
		return nil, errors.Join(err, h.keep(b))
	}

	if _, err := b.call(ctx, map[string]any{"op": "open", "device": info.ID}); err != nil {
		return nil, errors.Join(fmt.Errorf("open %s: %w", info.Name, err), b.Close())
	}

	return &Device{bridge: b, info: info, open: h.Open}, nil
}

// bridge returns the kept bridge, or a new one when none is kept or its process
// has ended meanwhile.
func (h *Host) bridge(ctx context.Context) (*Bridge, error) {
	h.mu.Lock()
	b := h.idle
	h.idle = nil
	h.mu.Unlock()

	if b == nil {
		return h.start(ctx)
	}

	select {
	case <-b.processDone:
		_ = b.Close() // the process has ended; this frees its pipes

		return h.start(ctx)
	default:
		return b, nil
	}
}

func (h *Host) keep(b *Bridge) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return b.Close()
	}

	h.idle = b

	return nil
}

// Close ends the kept bridge. An open Device has a bridge of its own.
func (h *Host) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.closed = true

	if h.idle == nil {
		return nil
	}

	return h.idle.Close()
}
