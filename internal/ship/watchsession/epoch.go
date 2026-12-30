package watchsession

import (
	"context"
	"sync"
)

// BindEpoch cancels a job when its original connection is retired. It performs
// no device I/O and does not hold an operation lease between files/network calls.
// The caller owns job admission and must call release to join the binding worker.
func (l *Manager) BindEpoch(ctx context.Context, epoch ConnectionEpoch) (bound context.Context, release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	l.mu.Lock()
	if l.closed || l.session == nil || l.epoch != epoch {
		l.mu.Unlock()
		return nil, nil, errEpochEnded
	}

	epochDone := l.epochDone
	l.mu.Unlock()

	bound, cancel := context.WithCancelCause(ctx)

	joined := make(chan struct{})
	go func() {
		defer close(joined)

		select {
		case <-epochDone:
			cancel(errEpochEnded)
		case <-bound.Done():
		}
	}()

	var once sync.Once

	release = func() { once.Do(func() { cancel(nil); <-joined }) }

	return bound, release, nil
}

// EpochError returns why a job bound to epoch cannot go on: its connection is
// gone, or ctx has ended. It is nil while the job can. It asks the Manager first,
// because the worker of BindEpoch may not have cancelled ctx yet.
func (l *Manager) EpochError(ctx context.Context, epoch ConnectionEpoch) error {
	l.mu.Lock()
	ended := l.closed || l.session == nil || l.epoch != epoch
	l.mu.Unlock()

	if ended {
		return errEpochEnded
	}

	return context.Cause(ctx)
}
