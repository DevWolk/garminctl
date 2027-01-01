package watchsession

import (
	"context"
	"errors"
	"time"
)

// lease owns one bounded exclusive operation group. Its connection and context are
// valid only until release; a background job takes a lease for every step.
type lease struct {
	owner     *Manager
	conn      *connection
	ctx       context.Context //nolint:containedctx // The lease owns this cancellation scope and releases it with its exclusive permit.
	cancel    context.CancelFunc
	admission func() // releases it
}

// release gives the watch back. A connection whose watch is gone ends here, before
// anyone else can get the slot: the next operation opens the watch again.
func (l *lease) release() error {
	m := l.owner

	if l.conn != nil {
		if l.conn.lost.Load() {
			m.dropAt(l.conn.epoch)
		}

		m.mu.Lock()
		l.conn.lastUse = time.Now()
		m.mu.Unlock()
	}

	l.cancel()

	err := m.freeSlot()

	l.admission()

	return err
}

// acquireCurrent scopes optional watch access without opening a new connection.
// A nil lease means that no watch is open, also when the one that was open ended
// while the caller waited for it.
func (m *Manager) acquireCurrent(ctx context.Context) (*lease, error) {
	epoch := m.CurrentEpoch()
	if epoch == 0 {
		return nil, m.over(ctx)
	}

	held, err := m.acquireAt(ctx, epoch)
	if errors.Is(err, ErrSessionChanged) {
		return nil, nil
	}

	return held, err
}

// leaseKey finds in a context the manager whose lease it belongs to.
type leaseKey struct{}

// errNested is a mistake in the code: the call would wait for itself until its lease ends.
var errNested = errors.New("this call has the watch already; an action that borrows it itself runs without a lease")

// acquireAt waits until the watch is free. It rejects a missing or changed
// expected connection without reopening; an expected epoch of zero takes any
// connection and opens one if needed.
func (m *Manager) acquireAt(ctx context.Context, expected ConnectionEpoch) (*lease, error) {
	if ctx.Value(leaseKey{}) == m {
		return nil, errNested
	}

	admission, err := m.gate.Enter(ctx)
	if err != nil {
		return nil, err
	}

	select {
	case m.slot <- struct{}{}:
		return m.lend(ctx, expected, admission)
	case <-ctx.Done():
	case <-m.lifetime.Done():
	}

	admission()

	return nil, m.over(ctx)
}

// lend makes a lease of the slot and the admission the caller has.
func (m *Manager) lend(ctx context.Context, expected ConnectionEpoch, admission func()) (*lease, error) {
	held := &lease{owner: m, admission: admission}
	held.ctx, held.cancel = context.WithTimeout(context.WithValue(ctx, leaseKey{}, m), operationLimit)

	m.mu.Lock()
	m.active = held
	m.mu.Unlock()

	conn, err := m.connect(held.ctx, expected)
	if err != nil {
		if broken := held.release(); !errors.Is(err, broken) { // else connect named it
			err = errors.Join(err, broken)
		}

		return nil, err
	}

	held.conn = conn

	return held, nil
}
