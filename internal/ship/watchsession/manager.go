package watchsession

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

// Opener connects to the device on demand. It bounds its own waiting.
type Opener func(ctx context.Context) (device.Device, error)

// ConnectionEpoch identifies one managed connection, independently of cache
// generations. A job must not continue on another epoch after reconnect/Drop.
type ConnectionEpoch uint64

// ErrSessionChanged means that a job's original connection is no longer current.
var ErrSessionChanged = errors.New("watch connection changed; restart the operation")

// errEpochEnded is what every use of a retired epoch gets. It is one value, so a
// job can tell whether its error already names it.
var errEpochEnded = fmt.Errorf("%w: %w", device.ErrDisconnected, ErrSessionChanged)

// errLetGo is what a use gets between LetGo and Allow.
var errLetGo = fmt.Errorf("%w: garminctl let go of it; choose Connect watch on its page", device.ErrDisconnected)

// operationLimit bounds one lease independently of a long sync/decode job.
const operationLimit = 10 * time.Minute

// connection is one opened watch. It is current first, then retired, then closed.
// It never goes back, and at most one of them is open.
type connection struct {
	*Session

	ctx     context.Context //nolint:containedctx // ends when the connection retires
	end     context.CancelFunc
	lastUse time.Time
}

// Manager owns the connection to the watch and lends it to one caller at a time.
//
// Whoever holds the slot is the only one that opens and closes transports. Anyone
// may retire the current connection: the holder of the slot then closes it before
// it opens another one or gives the slot back. mu guards the fields below it and is
// never held while a transport opens, works or closes.
type Manager struct {
	open     Opener
	gate     *lifecycle.Gate
	slot     chan struct{}
	lifetime context.Context //nolint:containedctx // Close ends it
	stop     context.CancelFunc

	mu      sync.Mutex
	current *connection
	retired *connection
	broken  error  // a transport did not close, so a second one could meet it
	letGo   bool   // nothing opens the watch before Allow
	active  *lease // holds the slot
	opened  ConnectionEpoch

	closeOnce sync.Once
	closed    chan struct{}
}

// NewManager opens nothing until the first use.
func NewManager(open Opener) *Manager {
	lifetime, stop := context.WithCancel(context.Background())

	return &Manager{
		open: open, gate: new(lifecycle.Gate), slot: make(chan struct{}, 1),
		lifetime: lifetime, stop: stop, closed: make(chan struct{}),
	}
}

// Gate admits the operations and jobs of this Manager; the runtime shares it.
func (m *Manager) Gate() *lifecycle.Gate { return m.gate }

// CurrentEpoch is a pure connection snapshot; zero means no open connection.
func (m *Manager) CurrentEpoch() ConnectionEpoch {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil {
		return 0
	}

	return m.current.epoch
}

// LetGo leaves the watch to other programs: it drops the current connection, and
// until Allow no use opens another one, also not one that waits already.
func (m *Manager) LetGo() {
	m.setLetGo(true)
	m.Drop()
}

// Allow lets the next use open the watch again after LetGo.
func (m *Manager) Allow() { m.setLetGo(false) }

func (m *Manager) setLetGo(letGo bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.letGo = letGo
}

// Drop retires the current connection without a lease.
func (m *Manager) Drop() { m.dropAt(m.CurrentEpoch()) }

// dropAt retires only the connection with that epoch, so late news of a lost watch
// cannot end a newer one.
func (m *Manager) dropAt(epoch ConnectionEpoch) {
	m.mu.Lock()

	conn, active := m.current, m.active
	if conn == nil || conn.epoch != epoch {
		m.mu.Unlock()
		return
	}

	m.retire()
	m.mu.Unlock()

	if active != nil {
		conn.Abort()
		return
	}

	select {
	case m.slot <- struct{}{}:
		_ = m.freeSlot() // the next use reports a watch that could not be closed
	default: // whoever has the slot closes it
	}
}

// retire ends the lease at work and the current connection. mu is held.
func (m *Manager) retire() {
	if m.active != nil {
		m.active.cancel()
	}

	if m.current != nil {
		m.current.end()
		m.retired, m.current = m.current, nil
	}
}

// lockSettled closes a retired connection and returns with mu held. The caller has
// the slot, so the only transport that can be open afterwards is that of the current
// connection, or one that did not close, which broken names.
func (m *Manager) lockSettled() {
	m.mu.Lock()

	conn := m.retired
	if conn == nil {
		return
	}

	m.mu.Unlock()

	err := conn.Close()

	m.mu.Lock()
	m.retired, m.broken = nil, err
}

// freeSlot gives the slot back and reports a transport that did not close.
func (m *Manager) freeSlot() error {
	m.lockSettled()
	defer m.mu.Unlock()

	m.active = nil

	<-m.slot

	return m.broken
}

// connect returns the connection for the holder of the slot and opens one if
// expected is zero and none is open.
func (m *Manager) connect(ctx context.Context, expected ConnectionEpoch) (*connection, error) {
	m.lockSettled()
	conn, broken, letGo, over := m.current, m.broken, m.letGo, m.over(ctx)
	m.mu.Unlock()

	// The end of the expected connection comes first: a Drop also cancels ctx, and
	// who asks for that connection does not care whether its transport closed.
	ended := expected != 0 && (conn == nil || conn.epoch != expected)

	switch {
	case ended && !errors.Is(over, lifecycle.ErrStopped):
		return nil, errEpochEnded
	case over != nil:
		return nil, over
	case broken != nil:
		return nil, fmt.Errorf("watch cleanup failed: %w", broken)
	case conn != nil:
		return conn, nil
	case letGo:
		return nil, errLetGo
	default:
		return m.openConnection(ctx)
	}
}

// openConnection opens the watch for connect, which saw that no transport is open.
// Only the holder of the slot changes that.
func (m *Manager) openConnection(ctx context.Context) (*connection, error) {
	dev, err := m.open(ctx)
	if err != nil {
		return nil, err
	}

	conn := &connection{Session: New(dev)}
	conn.ctx, conn.end = context.WithCancel(context.Background())

	m.mu.Lock()
	defer m.mu.Unlock()

	m.opened++
	conn.epoch = m.opened
	m.current = conn

	err = m.over(ctx)
	if err == nil && m.letGo {
		err = errLetGo
	}

	if err != nil {
		m.retire() // the watch came too late

		return nil, err
	}

	return conn, nil
}

// over says why nothing can start or go on: the Manager is closed or ctx ended.
func (m *Manager) over(ctx context.Context) error {
	if m.lifetime.Err() != nil {
		return errors.Join(lifecycle.ErrStopped, ctx.Err())
	}

	return ctx.Err()
}

// Close stops this owner, cancels its active group/open and joins ownership
// before closing. A deadline reports incomplete cleanup; a later Close can join
// again. It does not stop the runtime's shared Gate or other resource owners.
func (m *Manager) Close(ctx context.Context) error {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		conn, active := m.current, m.active
		m.stop()
		m.retire()
		m.mu.Unlock()

		// The cleanup goes on when the deadline of a caller has passed.
		go func() {
			if active != nil && conn != nil {
				conn.Abort()
			}

			m.slot <- struct{}{}

			_ = m.freeSlot() // broken keeps the error

			close(m.closed)
		}()
	})

	select {
	case <-m.closed:
		m.mu.Lock()
		defer m.mu.Unlock()

		return m.broken
	case <-ctx.Done():
		return ctx.Err()
	}
}
