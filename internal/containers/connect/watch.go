package connect

import (
	"cmp"
	"context"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *Cloud) withWatch[T any](ctx context.Context, body func(context.Context, *watchsession.Session) (T, error)) (T, error) {
	return c.watch.UseAt(ctx, c.epoch, body)
}

// ended returns why the work with the watch cannot go on: it was cancelled, or the
// watch is gone. It is nil while the work can.
func (c *Cloud) ended(ctx context.Context) error { return c.watch.EpochError(ctx, c.epoch) }

// turn waits until no other pull of this process is at work. There is no turn for a
// watch that is gone by then.
func (c *Cloud) turn(ctx context.Context) (end func(), err error) {
	end, err = c.deliveries.begin(ctx)
	if err != nil {
		return nil, cmp.Or(c.ended(ctx), err)
	}

	if err := c.ended(ctx); err != nil {
		end()
		return nil, err
	}

	return end, nil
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
