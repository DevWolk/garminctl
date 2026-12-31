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
func (l *Manager) Use[T any](ctx context.Context, body func(context.Context, *Session) (T, error)) (T, error) {
	return l.UseAt(ctx, 0, body)
}

// UseAt is Use for one step of a job: the watch must still be connected as epoch
// and is not opened again. Zero stands for any connection, as in Use.
func (l *Manager) UseAt[T any](ctx context.Context, epoch ConnectionEpoch, body func(context.Context, *Session) (T, error)) (T, error) {
	held, err := l.acquireAt(ctx, epoch)
	if err != nil {
		var none T

		return none, &OpenError{Err: err}
	}

	return held.use(body)
}

// UseCurrent is Use for an answer that the watch only adds to. It opens no
// watch: when none is open, body gets no session. It fails without body only when
// the caller left or the application is stopping, and not with an OpenError.
func (l *Manager) UseCurrent[T any](ctx context.Context, body func(context.Context, *Session) (T, error)) (T, error) {
	var none T

	held, err := l.acquireCurrent(ctx)
	if err != nil {
		return none, err
	}

	if held != nil {
		return held.use(body)
	}

	release, err := l.gate.Enter(ctx)
	if err != nil {
		return none, err
	}
	defer release()

	return body(ctx, nil)
}

// Connect opens the watch unless it is open and names the connection, for a job
// that borrows it step by step.
func (l *Manager) Connect(ctx context.Context) (ConnectionEpoch, error) {
	return l.Use(ctx, func(_ context.Context, sess *Session) (ConnectionEpoch, error) { return sess.Epoch(), nil })
}

// Job runs work that takes longer than one lease or should let others use the
// watch in between. It borrows the watch step by step, with UseAt and the epoch it
// gets, and ends when that connection does.
func (l *Manager) Job[T any](ctx context.Context, work func(context.Context, ConnectionEpoch) (T, error)) (T, error) {
	var none T

	epoch, err := l.Connect(ctx)
	if err != nil {
		return none, err
	}

	release, err := l.gate.EnterJob(ctx)
	if err != nil {
		return none, err
	}
	defer release()

	bound, unbind, err := l.BindEpoch(ctx, epoch)
	if err != nil {
		return none, err
	}
	defer unbind()

	value, err := work(bound, epoch)

	cancelled := errors.Is(err, context.Canceled) && ctx.Err() == nil // not by the caller
	if ended := l.EpochError(ctx, epoch); cancelled && ended != nil {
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

	return body(l.ctx, l.session)
}
