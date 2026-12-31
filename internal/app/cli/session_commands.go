package cli

import (
	"context"

	musiccli "github.com/DevWolk/garminctl/internal/containers/music/ui/cli"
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
	_, err := c.runtime.Manager().UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, body(ctx, sess)
	})

	return err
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
	epoch, err := c.runtime.Manager().Connect(ctx)
	if err != nil {
		return err
	}

	c.epoch = epoch

	return c.runBoundJob(ctx, func(ctx context.Context) error { return command(ctx, args) })
}
