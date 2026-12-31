package watchsession

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

// lease owns one bounded exclusive operation group. Its session and context are
// valid only until release; a background job takes a lease for every step.
type lease struct {
	owner            *Manager
	session          *Session
	epoch            ConnectionEpoch
	ctx              context.Context //nolint:containedctx // The lease owns this cancellation scope and releases it with its exclusive permit.
	cancel           context.CancelFunc
	releaseAdmission func()
	once             sync.Once
	err              error
}

// release ends ownership, closes any retired connection and releases admission.
// A connection whose watch is gone ends here, before anyone else can get the
// slot: the next operation opens the watch again. Concurrent or repeated calls
// return the same cleanup result.
func (l *lease) release() error {
	l.once.Do(func() {
		owner := l.owner
		if l.session != nil && l.session.lost.Load() {
			owner.dropAt(l.epoch)
		}

		l.cancel()

		for {
			l.err = errors.Join(l.err, owner.closeRetired())
			owner.mu.Lock()
			if owner.retired != nil {
				owner.mu.Unlock()
				continue
			}

			owner.active = nil
			if owner.session != nil && l.session != nil {
				owner.lastUse = time.Now()
			}
			// Drop observes either this owner or an available slot. There is no
			// gap in which a retirement can miss both cleanup paths.
			<-owner.slot
			owner.mu.Unlock()

			break
		}

		l.releaseAdmission()
	})

	return l.err
}

// acquireCurrent scopes optional watch access without opening a new connection.
// A nil lease means that no watch is open, also when the one that was open ended
// while the caller waited for it.
func (l *Manager) acquireCurrent(ctx context.Context) (*lease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	l.mu.Lock()
	closed, present, epoch := l.closed, l.session != nil, l.epoch
	l.mu.Unlock()

	if closed {
		return nil, lifecycle.ErrStopped
	}

	if !present {
		return nil, nil
	}

	held, err := l.acquireAt(ctx, epoch)
	if errors.Is(err, ErrSessionChanged) {
		return nil, nil
	}

	return held, err
}

// acquireAt waits until the watch is free. It rejects a missing or changed
// expected connection without reopening; an expected epoch of zero takes any
// connection and opens one if needed.
func (l *Manager) acquireAt(ctx context.Context, expected ConnectionEpoch) (*lease, error) {
	release, err := l.gate.Enter(ctx)
	if err != nil {
		return nil, err
	}

	select {
	case l.slot <- struct{}{}:
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	case <-l.stopped:
		release()
		return nil, lifecycle.ErrStopped
	}

	return l.acquireReserved(ctx, expected, release)
}

// acquireReserved consumes one reserved admission permit and the held slot.
func (l *Manager) acquireReserved(ctx context.Context, expected ConnectionEpoch, release func()) (*lease, error) {
	// Bound one operation group independently of a long sync/decode job.
	// A shorter request/job deadline still wins. A release never cancels its parent.
	groupCtx, cancel := context.WithTimeout(ctx, l.operationLimit)
	held := &lease{owner: l, ctx: groupCtx, cancel: cancel, releaseAdmission: release}
	l.mu.Lock()
	if l.closed || ctx.Err() != nil {
		var stopped error
		if l.closed {
			stopped = lifecycle.ErrStopped
		}
		l.mu.Unlock()

		// The release closes a transport retired while this slot was held and
		// frees the slot under mu, so a concurrent dropAt sees either this
		// holder or a free slot and the retired transport is never left open.
		return nil, errors.Join(stopped, ctx.Err(), held.release())
	}

	l.active = held
	l.mu.Unlock()

	session, epoch, err := l.connection(groupCtx, expected)
	if err != nil {
		return nil, errors.Join(err, held.release())
	}

	if err := l.bindLease(held, session, epoch); err != nil {
		return nil, errors.Join(err, held.release())
	}

	return held, nil
}

func (l *Manager) bindLease(held *lease, session *Session, epoch ConnectionEpoch) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed || held.ctx.Err() != nil || l.session != session || l.epoch != epoch {
		var stopped error
		if l.closed {
			stopped = lifecycle.ErrStopped
		}

		if l.session != session || l.epoch != epoch {
			stopped = errors.Join(stopped, ErrSessionChanged)
		}

		return errors.Join(stopped, held.ctx.Err())
	}

	held.session, held.epoch = session, epoch

	return nil
}
