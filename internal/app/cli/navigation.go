package cli

import (
	"context"

	navigationcli "github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *cli) gpx(ctx context.Context, sess *watchsession.Session, args []string) error {
	return (&navigationcli.Command{Out: c.out, JSON: c.asJSON}).Run(ctx, sess, args)
}
