package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/containers/health"
	healthcli "github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *cli) healthCLI(access health.AccountAccess) *healthcli.Command {
	return &healthcli.Command{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON, Profile: fit.MustProfile(), Access: access}
}

// activities reads through the runtime's shared activity coordinator.
func (c *cli) activities(ctx context.Context, args []string) error {
	return c.healthCLI(health.AccountAccess{}).Activities(ctx, c.runtime.Activities.Activities, args)
}

// analyze runs outside a session: the history comes from the shared activity
// coordinator and each watch or account read takes its own lease.
func (c *cli) analyze(ctx context.Context, args []string) error {
	access := app.HealthAccess(c.runtime, gc.New(gc.DefaultStorePath()))
	analyst := health.Analyst{
		Activities: c.runtime.Activities,
		Profile:    fit.MustProfile(),
		AccessFor:  access,
		Wait:       true, // the process ends before a background decode would
		Lease: func(ctx context.Context, fn func(context.Context, *watchsession.Session) error) error {
			return c.withLease(ctx, fn)
		},
	}

	return c.healthCLI(health.AccountAccess{}).Analyze(ctx, analyst, args)
}

func (c *cli) activity(ctx context.Context, sess *watchsession.Session, args []string) error {
	return c.healthCLI(health.AccountAccess{}).Activity(ctx, sess, args)
}

func (c *cli) health(ctx context.Context, sess *watchsession.Session, args []string) error {
	account := gc.New(gc.DefaultStorePath())
	return c.healthCLI(app.HealthAccess(c.runtime, account)(sess)).Health(ctx, args)
}
