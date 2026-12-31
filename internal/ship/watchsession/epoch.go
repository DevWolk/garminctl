package watchsession

import "context"

// BindEpoch cancels a job when its original connection is retired. It performs
// no device I/O and does not hold an operation lease between files/network calls.
// The caller owns job admission and must call release.
func (m *Manager) BindEpoch(ctx context.Context, epoch ConnectionEpoch) (bound context.Context, release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	m.mu.Lock()
	conn := m.current
	m.mu.Unlock()

	if conn == nil || conn.epoch != epoch {
		return nil, nil, errEpochEnded
	}

	bound, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(conn.ctx, func() { cancel(errEpochEnded) })

	return bound, func() { stop(); cancel(nil) }, nil
}

// EpochError returns why a job bound to epoch cannot go on: its connection is
// gone, or ctx has ended. It is nil while the job can. It asks the Manager first,
// because BindEpoch cancels ctx a moment after the connection.
func (m *Manager) EpochError(ctx context.Context, epoch ConnectionEpoch) error {
	if m.CurrentEpoch() != epoch {
		return errEpochEnded
	}

	return context.Cause(ctx)
}
