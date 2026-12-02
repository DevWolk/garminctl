package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/app"
	upkeepcli "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *cli) upkeep(ctx context.Context, sess *watchsession.Session, args []string) error {
	return (&upkeepcli.Command{Out: c.out, JSON: c.asJSON, Satellite: app.SatelliteConfig(), CacheDir: paths.Cache()}).Run(ctx, sess, args)
}
