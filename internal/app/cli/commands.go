package cli

import (
	"context"

	"github.com/samber/do/v2"

	applicationcli "github.com/DevWolk/garminctl/internal/containers/application/ui/cli"
	appscli "github.com/DevWolk/garminctl/internal/containers/apps/ui/cli"
	connectcli "github.com/DevWolk/garminctl/internal/containers/connect/ui/cli"
	healthcli "github.com/DevWolk/garminctl/internal/containers/health/ui/cli"
	musiccli "github.com/DevWolk/garminctl/internal/containers/music/ui/cli"
	navigationcli "github.com/DevWolk/garminctl/internal/containers/navigation/ui/cli"
	settingscli "github.com/DevWolk/garminctl/internal/containers/settings/ui/cli"
	storecli "github.com/DevWolk/garminctl/internal/containers/store/ui/cli"
	updatescli "github.com/DevWolk/garminctl/internal/containers/updates/ui/cli"
	upkeepcli "github.com/DevWolk/garminctl/internal/containers/upkeep/ui/cli"
	watchcli "github.com/DevWolk/garminctl/internal/containers/watch/ui/cli"
	workoutscli "github.com/DevWolk/garminctl/internal/containers/workouts/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// sessionCommand uses the session the dispatcher leased for it.
type sessionCommand func(context.Context, *watchsession.Session, []string) error

// service resolves a feature's command. Every registration is resolved by a test
// of the container, so a missing one is a mistake in the code.
func service[T any](c *cli) T { return do.MustInvoke[T](c.services) }

func session[T any](c *cli, run func(T, context.Context, *watchsession.Session, []string) error) sessionCommand {
	return func(ctx context.Context, sess *watchsession.Session, args []string) error {
		return run(service[T](c), ctx, sess, args)
	}
}

func job[T any](c *cli, run func(T, context.Context, []string) error) jobCommand {
	return func(ctx context.Context, args []string) error { return run(service[T](c), ctx, args) }
}

// sessionCommands are the commands that hold the watch while they run.
func (c *cli) sessionCommands() map[string]sessionCommand {
	return map[string]sessionCommand{
		"settings":      session(c, (*settingscli.Command).Run),
		cloudCommand:    session(c, (*connectcli.Command).Run),
		"activity":      session(c, (*healthcli.Command).Activity),
		"gpx":           session(c, (*navigationcli.Command).Run),
		"health":        session(c, (*healthcli.Command).Health),
		workoutsCommand: session(c, (*workoutscli.Command).Run),
		"store":         session(c, (*storecli.Command).Run),
		"updates":       session(c, (*updatescli.Command).Updates),
		"software":      session(c, (*updatescli.Command).Software),
		"upkeep":        session(c, (*upkeepcli.Command).Run),
		musicCommand:    session(c, (*musiccli.Command).Run),
		"apps":          session(c, (*appscli.Commands).List),
		"app-hide":      session(c, (*appscli.Commands).Hide),
		"app-show":      session(c, (*appscli.Commands).Show),
		"app-restore":   session(c, (*appscli.Commands).Restore),
		"app-pending":   session(c, (*appscli.Commands).Pending),
		"app-order":     session(c, (*appscli.Commands).Order),
		"app-favourite": session(c, (*appscli.Commands).Favourite),
		"app-rm":        session(c, (*appscli.Commands).Remove),
		"app-settings":  session(c, (*appscli.Commands).Settings),
		"app-schema":    session(c, (*appscli.Commands).Schema),
		"info":          session(c, (*watchcli.Commands).Info),
		"ls":            session(c, (*watchcli.Commands).List),
		"cat":           session(c, (*watchcli.Commands).Cat),
		"put":           session(c, (*watchcli.Commands).Put),
		"rm":            session(c, (*watchcli.Commands).Remove),
		"mkdir":         session(c, (*watchcli.Commands).Mkdir),
		"hidden":        session(c, (*watchcli.Commands).Hidden),
		"mtp":           session(c, (*watchcli.Commands).MTP),
		"decode":        session(c, (*watchcli.Commands).Decode),
	}
}

// jobCommands are the commands that take their own leases, one operation at a
// time.
func (c *cli) jobCommands() map[string]jobCommand {
	return map[string]jobCommand{
		cloudCommand: c.cloudSync,
		"activities": job(c, (*healthcli.Command).Activities),
		"analyze":    job(c, (*healthcli.Command).Analyze),
		"backup":     c.backup,
	}
}

// withoutWatch returns the command that leaves the watch alone, or nil.
func (c *cli) withoutWatch(cmd string, args []string) jobCommand {
	switch cmd {
	case devicesCommand:
		return job(c, (*watchcli.Commands).Devices)
	case applicationCommand:
		return job(c, (*applicationcli.Command).Run)
	}

	if len(args) == 0 {
		return nil
	}

	switch cmd + " " + args[0] {
	case cloudCommand + " login", cloudCommand + " mfa", cloudCommand + " logout":
		return job(c, (*connectcli.Command).Account)
	case workoutsCommand + " exercises":
		return func(_ context.Context, args []string) error {
			return service[*workoutscli.Command](c).Exercises(args[1:])
		}
	case workoutsCommand + " rm":
		return func(ctx context.Context, args []string) error {
			return service[*workoutscli.Command](c).Remove(ctx, args[1:])
		}
	}

	return nil
}

// cloudSync runs sync as a runtime job bound to the epoch of the initial lease;
// it holds no lease itself, and the job takes its own operation groups.
func (c *cli) cloudSync(ctx context.Context, args []string) error {
	return service[*connectcli.Command](c).Sync(ctx, c.epoch, args[1:])
}
