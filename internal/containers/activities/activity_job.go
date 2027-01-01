package activities

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// activityDecodeJob is one background decode that several callers may wait for.
type activityDecodeJob struct {
	done chan struct{}
	err  error // published before closing done
}

type activityJobKey struct {
	epoch watchsession.ConnectionEpoch
	path  string
}

// ActivityCoordinator decodes the activities of the watch in the background, one job for
// each connection, which goes on when the caller who waits for it leaves. It borrows the
// watch for one file at a time, so a caller holds no lease meanwhile.
type ActivityCoordinator struct {
	ctx     context.Context //nolint:containedctx // This owner derives, cancels and joins its runtime lifetime.
	cancel  context.CancelFunc
	watch   *watchsession.Manager
	profile *fit.Profile
	cache   string // folder for what was read from the files of a watch
	mu      sync.Mutex
	jobs    map[activityJobKey]*activityDecodeJob
	closed  bool
}

// NewActivityCoordinator uses the same admission Gate and watch as other jobs. cache
// is the folder that keeps what was read from the files of a watch.
func NewActivityCoordinator(parent context.Context, watch *watchsession.Manager, profile *fit.Profile, cache string) *ActivityCoordinator {
	ctx, cancel := context.WithCancel(parent)
	return &ActivityCoordinator{ctx: ctx, cancel: cancel, watch: watch, profile: profile, cache: cache, jobs: make(map[activityJobKey]*activityDecodeJob)}
}

// Activities returns cached progress or waits for its own stable decode handle.
// Cancelling a waiter never cancels a shared job.
func (c *ActivityCoordinator) Activities(ctx context.Context, wait bool) (*ActivityList, error) {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()

	if closed {
		return nil, lifecycle.ErrStopped
	}

	var epoch watchsession.ConnectionEpoch

	scan, err := c.watch.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*activityScan, error) {
		epoch = sess.Epoch()

		return newActivityReader(c.profile, sess).scanActivities(ctx, c.cache)
	})
	if err != nil {
		return nil, err
	}

	if len(scan.todo) == 0 {
		return scan.list, nil
	}

	job, err := c.start(ctx, activityJobKey{epoch: epoch, path: scan.cachePath}, scan)
	if err != nil {
		return nil, err
	}

	if !wait {
		return scan.list, nil
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-job.done:
		if job.err != nil {
			return nil, job.err
		}

		return c.Activities(ctx, false)
	}
}

func (c *ActivityCoordinator) start(ctx context.Context, key activityJobKey, scan *activityScan) (*activityDecodeJob, error) {
	release, err := c.watch.Gate().EnterJob(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	if c.closed || c.ctx.Err() != nil {
		c.mu.Unlock()
		release()

		return nil, errors.Join(lifecycle.ErrStopped, c.ctx.Err())
	}

	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		release()

		return nil, err
	}

	if job := c.jobs[key]; job != nil {
		c.mu.Unlock()
		release()

		return job, nil
	}

	job := &activityDecodeJob{done: make(chan struct{})}
	c.jobs[key] = job

	c.mu.Unlock()
	go c.run(key, scan, job, release)

	return job, nil
}

func (c *ActivityCoordinator) run(key activityJobKey, scan *activityScan, job *activityDecodeJob, release func()) {
	ctx, cancel := context.WithTimeout(c.ctx, time.Hour)
	defer cancel()

	job.err = c.decode(ctx, key, scan.todo)
	if job.err != nil && !errors.Is(job.err, context.Canceled) {
		slog.WarnContext(ctx, "activity decode failed", "error", job.err)
	}

	release()
	c.mu.Lock()
	delete(c.jobs, key)
	close(job.done)
	c.mu.Unlock()
}

func (c *ActivityCoordinator) decode(ctx context.Context, key activityJobKey, entries []device.Entry) error {
	bound, release, err := c.watch.BindEpoch(ctx, key.epoch)
	if err != nil {
		return err
	}
	defer release()

	for _, entry := range entries {
		if err = c.decodeFile(bound, key, entry); err != nil {
			break
		}
	}

	if ended := c.watch.EpochError(bound, key.epoch); ended != nil && !errors.Is(err, ended) {
		err = errors.Join(err, ended)
	}

	return err
}

func (c *ActivityCoordinator) decodeFile(ctx context.Context, key activityJobKey, entry device.Entry) error {
	_, err := c.watch.UseAt(ctx, key.epoch, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, newActivityReader(c.profile, sess).decodeInto(ctx, key.path, entry)
	})

	return err
}

// Close cancels and joins registered decoders before the watch owner closes.
// A deadline reports incomplete shutdown and does not discard live job owners.
func (c *ActivityCoordinator) Close(ctx context.Context) error {
	c.mu.Lock()
	c.closed = true

	jobs := make([]*activityDecodeJob, 0, len(c.jobs))
	for _, job := range c.jobs {
		jobs = append(jobs, job)
	}
	c.mu.Unlock()
	c.cancel()

	for _, job := range jobs {
		select {
		case <-job.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return nil
}
