package watchsession

import (
	"context"
	"errors"
)

// OpenError says that the watch was not lent and the work did not start: none is
// connected, the connection of a job is gone, the caller left while it waited, or
// the application is stopping.
type OpenError struct{ Err error }

func (e *OpenError) Error() string { return e.Err.Error() }

func (e *OpenError) Unwrap() error { return e.Err }

// Use lends the watch to body, takes it back and returns what body returned, a
// value beside an error too. It opens the watch when none is open and ends the
// connection when a call of body found the watch gone. An error before body is an
// OpenError. body keeps neither the context nor the session, and ends within the
// ten minutes of one lease.
func (m *Manager) Use[T any](ctx context.Context, body func(context.Context, *Session) (T, error)) (T, error) {
	return m.UseAt(ctx, 0, body)
}

// UseAt is Use for one step of a job: the watch must still be connected as epoch
// and is not opened again. Zero stands for any connection, as in Use.
func (m *Manager) UseAt[T any](ctx context.Context, epoch ConnectionEpoch, body func(context.Context, *Session) (T, error)) (T, error) {
	held, err := m.acquireAt(ctx, epoch)
	if err != nil {
		var none T

		return none, &OpenError{Err: err}
	}

	return held.use(body)
}

// Reach says which watch may add to an answer that exists without one, too.
type Reach int

// The page asks for what is at hand; a command and an assistant may open the watch.
const (
	AnyWatch       Reach = iota + 1 // opens one when none is open
	ConnectedWatch                  // only the one that is open already
)

// UseWithin is Use for AnyWatch and UseCurrent for ConnectedWatch.
func (m *Manager) UseWithin[T any](ctx context.Context, reach Reach, body func(context.Context, *Session) (T, error)) (T, error) {
	if reach == AnyWatch {
		return m.Use(ctx, body)
	}

	return m.UseCurrent(ctx, body)
}

// UseCurrent is Use for an answer that the watch only adds to. It opens no
// watch: when none is open, body gets no session. It fails without body only when
// the caller left or the application is stopping, and not with an OpenError.
func (m *Manager) UseCurrent[T any](ctx context.Context, body func(context.Context, *Session) (T, error)) (T, error) {
	var none T

	held, err := m.acquireCurrent(ctx)
	if err != nil {
		return none, err
	}

	if held != nil {
		return held.use(body)
	}

	release, err := m.gate.Enter(ctx)
	if err != nil {
		return none, err
	}
	defer release()

	return body(ctx, nil)
}

// Connect opens the watch unless it is open and names the connection, for a job
// that borrows it step by step.
func (m *Manager) Connect(ctx context.Context) (ConnectionEpoch, error) {
	return m.Use(ctx, func(_ context.Context, sess *Session) (ConnectionEpoch, error) { return sess.Epoch(), nil })
}

// Job runs work that takes longer than one lease or should let others use the
// watch in between. It borrows the watch step by step, with UseAt and the epoch it
// gets, and ends when that connection does.
func (m *Manager) Job[T any](ctx context.Context, work func(context.Context, ConnectionEpoch) (T, error)) (T, error) {
	var none T

	epoch, err := m.Connect(ctx)
	if err != nil {
		return none, err
	}

	release, err := m.gate.EnterJob(ctx)
	if err != nil {
		return none, err
	}
	defer release()

	bound, unbind, err := m.BindEpoch(ctx, epoch)
	if err != nil {
		return none, err
	}
	defer unbind()

	value, err := work(bound, epoch)

	cancelled := errors.Is(err, context.Canceled) && ctx.Err() == nil // not by the caller
	if ended := m.EpochError(ctx, epoch); cancelled && ended != nil {
		err = ended
	}

	return value, err
}

// use runs body with the lease and gives it back, also when body panics: the HTTP
// server goes on after that. A watch that could not be closed does not take an
// answer back: the next use reports it, and so does Close.
func (l *lease) use[T any](body func(context.Context, *Session) (T, error)) (value T, err error) {
	defer func() {
		if closeErr := l.release(); err != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	return body(l.ctx, l.conn.Session)
}
