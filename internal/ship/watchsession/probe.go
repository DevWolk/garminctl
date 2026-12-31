package watchsession

import (
	"context"
	"errors"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
)

// ProbeObservation is a fresh transport observation or an explicit skipped
// check. Skipped never turns an old connection flag into new evidence.
type ProbeObservation uint8

// Probe outcomes distinguish an answer, no usable session and no observation.
const (
	ProbeSkipped ProbeObservation = iota
	ProbeConnected
	ProbeDisconnected
)

// ProbeIfIdle never waits for an operation lease or opens a new connection.
// quiet suppresses checks soon after an operation group finished. Callers retain
// their previous observation when the outcome is ProbeSkipped, including errors
// that do not prove transport disconnection.
func (m *Manager) ProbeIfIdle(ctx context.Context, quiet time.Duration) (ProbeObservation, error) {
	if err := ctx.Err(); err != nil {
		return ProbeSkipped, err
	}

	m.mu.Lock()
	conn := m.current
	recent := conn != nil && time.Since(conn.lastUse) < quiet
	m.mu.Unlock()

	if conn == nil {
		return ProbeDisconnected, nil
	}

	if recent || m.gate.Snapshot().Operations > 0 {
		return ProbeSkipped, nil
	}

	admission, err := m.gate.Enter(ctx)
	if err != nil {
		return ProbeSkipped, err
	}

	select {
	case m.slot <- struct{}{}:
	default:
		admission()
		return ProbeSkipped, nil
	}

	held, err := m.lend(ctx, conn.epoch, admission)
	if err != nil {
		if errors.Is(err, ErrSessionChanged) && m.CurrentEpoch() == 0 {
			return ProbeDisconnected, err
		}

		return ProbeSkipped, err
	}

	_, err = held.use(func(ctx context.Context, sess *Session) (device.Entry, error) { return sess.Stat(ctx, "GARMIN") })

	// The connection may have ended, or given way to another one, after Stat. Its
	// answer is then no news of the current one.
	switch current := m.CurrentEpoch(); {
	case current == 0:
		return ProbeDisconnected, err
	case current != conn.epoch || err != nil:
		return ProbeSkipped, err
	default:
		return ProbeConnected, nil
	}
}
