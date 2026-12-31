// Package process owns the shared watch and jobs of one backend process.
// Composition in internal/app builds it; shells receive it through their own
// narrow interfaces.
package process

import (
	"context"
	"errors"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Runtime owns one process's watch Manager, its sync and activity jobs and the
// Connect deliveries.
type Runtime struct {
	manager    *watchsession.Manager
	Sync       *connect.SyncCoordinator
	Activities *activities.ActivityCoordinator
	deliveries *connect.Deliveries
	ctx        context.Context //nolint:containedctx // The runtime owns, cancels and joins this lifetime, never a request lifetime.
	cancel     context.CancelFunc
}

// New builds the owners of one process, which share the gate of the watch. cache is
// the folder for what can be read again.
func New(parent context.Context, open watchsession.Opener, cache string) *Runtime {
	ctx, cancel := context.WithCancel(parent)
	manager := watchsession.NewManager(open)

	return &Runtime{
		manager:    manager,
		deliveries: connect.NewDeliveries(),
		Sync:       connect.NewSyncCoordinator(ctx, manager.Gate()),
		Activities: activities.NewActivityCoordinator(ctx, manager, fit.MustProfile(), cache),
		ctx:        ctx,
		cancel:     cancel,
	}
}

// Manager is the runtime's watch owner.
func (r *Runtime) Manager() *watchsession.Manager { return r.manager }

// Deliveries is where the pulls of this runtime take turns; every Cloud of it
// shares them.
func (r *Runtime) Deliveries() *connect.Deliveries { return r.deliveries }

// Context is the runtime lifetime used by server requests and owned workers.
func (r *Runtime) Context() context.Context { return r.ctx }

// Stop rejects new work and cancels all existing owners without waiting.
func (r *Runtime) Stop() {
	r.manager.Gate().Stop()
	r.cancel()
}

// Close cancels the jobs and requests, waits for them and closes the watch last: the
// file that a started write replaces is gone already. What is still at work after two
// thirds of the caller's time is cut off, and the transport has the rest to end it.
func (r *Runtime) Close(ctx context.Context) error {
	r.Stop()

	work := ctx

	if deadline, ok := ctx.Deadline(); ok {
		limited, cancel := context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/3))
		defer cancel()

		work = limited
	}

	return errors.Join(r.Sync.Close(work), r.Activities.Close(work), r.manager.Gate().Wait(work), r.manager.Close(ctx))
}
