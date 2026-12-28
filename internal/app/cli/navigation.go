package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/navigation"
	navigationcli "github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *cli) gpx(ctx context.Context, sess *watchsession.Session, args []string) error {
	return (&navigationcli.Command{Out: c.out, JSON: c.asJSON, Actions: navigation.New()}).Run(ctx, sess, args)
}
