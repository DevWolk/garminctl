package cli

import (
	"context"
	"errors"

	musiccli "github.com/DevWolk/garminctl/internal/containers/music/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// runSession uses the runtime's existing Manager for extracted adapters.
// runFeature owns runtime shutdown for session and job commands.
func (c *cli) runSession(ctx context.Context, command sessionCommand, args []string) error {
	return c.withSessionAt(ctx, 0, func(ctx context.Context, sess *watchsession.Session) error {
		return command(ctx, sess, args)
	})
}

// withSessionAt scopes one bounded group to the existing Manager and epoch.
func (c *cli) withSessionAt(ctx context.Context, epoch watchsession.ConnectionEpoch, body func(context.Context, *watchsession.Session) error) error {
	manager := c.runtime.Manager()

	lease, err := manager.AcquireAt(ctx, epoch)
	if err != nil {
		return err
	}

	err = body(lease.Context(), lease.Session())
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, manager.DropAt(lease.Epoch()))
	}

	return errors.Join(err, lease.Release())
}

// sessionJob returns the music job of cmd, or nil.
func (c *cli) sessionJob(cmd string, args []string) jobCommand {
	if cmd != musicCommand || !deviceJob(cmd, args) {
		return nil
	}

	if args[0] == "add" {
		return job(c, func(music *musiccli.Command, ctx context.Context, args []string) error {
			return music.Add(ctx, args[1:], c.inEpoch)
		})
	}

	return job(c, func(music *musiccli.Command, ctx context.Context, args []string) error {
		return music.Remove(ctx, args[1:], c.inEpoch)
	})
}

// inEpoch leases the session of the job's watch connection for one operation.
func (c *cli) inEpoch(ctx context.Context, body func(context.Context, *watchsession.Session) error) error {
	return c.withSessionAt(ctx, c.epoch, body)
}

// runSessionJob connects once, then releases the initial lease before job/epoch
// admission. Host I/O and per-file operations retain the original batch order.
func (c *cli) runSessionJob(ctx context.Context, command jobCommand, args []string) error {
	lease, err := c.runtime.Manager().Acquire(ctx)
	if err != nil {
		return err
	}

	c.epoch = lease.Epoch()
	if err := lease.Release(); err != nil {
		return err
	}

	return c.runBoundJob(ctx, func(ctx context.Context) error { return command(ctx, args) })
}
