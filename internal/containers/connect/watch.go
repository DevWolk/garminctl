package connect

import (
	"context"
	"errors"
	"fmt"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// NewJobCloud performs sync without retaining a request's operation lease.
// Sync binds its lifetime to epoch and acquires only bounded device groups.
// Bounded actions use NewCloud with their already leased Session.
func NewJobCloud(watch *watchsession.Manager, epoch watchsession.ConnectionEpoch, client *gc.Client, config Config) *Cloud {
	c := NewCloud(nil, client, config)
	c.watch, c.epoch = watch, epoch

	return c
}

func (c *Cloud) withWatch[T any](ctx context.Context, body func(context.Context, *watchsession.Session) (T, error)) (T, error) {
	if c.watch != nil {
		return c.watch.UseAt(ctx, c.epoch, body)
	}

	if c.session == nil {
		var none T

		return none, fmt.Errorf("%w: no watch connection", device.ErrDisconnected)
	}

	return body(ctx, c.session)
}

// ended returns why the work with the watch cannot go on: it was cancelled, or the
// watch is gone. It is nil while the work can.
func (c *Cloud) ended(ctx context.Context) error {
	if c.watch == nil {
		return errors.Join(ctx.Err(), c.session.Err())
	}

	return c.watch.EpochError(ctx, c.epoch)
}

func (c *Cloud) deviceXML(ctx context.Context) (*deviceinfo.DeviceXML, error) {
	return c.withWatch(ctx, func(ctx context.Context, sess *watchsession.Session) (*deviceinfo.DeviceXML, error) {
		return sess.DeviceXML(ctx)
	})
}

func (c *Cloud) list(ctx context.Context, dir string) ([]device.Entry, error) {
	return c.withWatch(ctx, func(ctx context.Context, sess *watchsession.Session) ([]device.Entry, error) {
		return sess.List(ctx, dir)
	})
}

func (c *Cloud) read(ctx context.Context, path string) ([]byte, error) {
	return c.withWatch(ctx, func(ctx context.Context, sess *watchsession.Session) ([]byte, error) {
		return sess.ReadFile(ctx, path)
	})
}

func (c *Cloud) invalidateApps(ctx context.Context) error {
	_, err := c.withWatch(ctx, func(_ context.Context, sess *watchsession.Session) (any, error) {
		gen := sess.Invalidate(apps.PathAppsConfig)
		if c.invalidated != nil {
			c.invalidated(sess, gen)
		}

		return nil, nil
	})

	return err
}
