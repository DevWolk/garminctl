package cli

import (
	"context"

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
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// sessionCommand uses the session the dispatcher leased for it.
type sessionCommand func(context.Context, *watchsession.Session, []string) error

// session runs a command of the feature command T, which is built now.
func session[T any](c *cli, run func(T, context.Context, *watchsession.Session, []string) error) sessionCommand {
	return func(ctx context.Context, sess *watchsession.Session, args []string) error {
		feature, err := di.Get[T](c.services)
		if err != nil {
			return err
		}

		return run(feature, ctx, sess, args)
	}
}

// job is session without a lease held for the command.
func job[T any](c *cli, run func(T, context.Context, []string) error) jobCommand {
	return func(ctx context.Context, args []string) error {
		feature, err := di.Get[T](c.services)
		if err != nil {
			return err
		}

		return run(feature, ctx, args)
	}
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
		cloudCommand: job(c, func(cloud *connectcli.Command, ctx context.Context, args []string) error {
			// The job is bound to the connection of the first lease and holds
			// none itself.
			return cloud.Sync(ctx, c.epoch, args[1:])
		}),
		"activities": job(c, (*healthcli.Command).Activities),
		"analyze":    job(c, (*healthcli.Command).Analyze),
		"backup": job(c, func(watch *watchcli.Commands, ctx context.Context, args []string) error {
			return watch.Backup(ctx, &backupSource{cli: c}, args)
		}),
	}
}

// watchFreeCommands are the feature commands that leave the watch alone. The key
// is the command and its first argument, which is empty where every form is one.
func (c *cli) watchFreeCommands() map[[2]string]jobCommand {
	account := job(c, (*connectcli.Command).Account)

	return map[[2]string]jobCommand{
		{devicesCommand}:         job(c, (*watchcli.Commands).Devices),
		{applicationCommand}:     job(c, (*applicationcli.Command).Run),
		{cloudCommand, "login"}:  account,
		{cloudCommand, "mfa"}:    account,
		{cloudCommand, "logout"}: account,
		{workoutsCommand, "exercises"}: job(c, func(workouts *workoutscli.Command, _ context.Context, args []string) error {
			return workouts.Exercises(args[1:])
		}),
		{workoutsCommand, "rm"}: job(c, func(workouts *workoutscli.Command, ctx context.Context, args []string) error {
			return workouts.Remove(ctx, args[1:])
		}),
	}
}

// withoutWatch returns the command that leaves the watch alone, or nil.
func (c *cli) withoutWatch(cmd string, args []string) jobCommand {
	commands := c.watchFreeCommands()

	if len(args) > 0 {
		if command := commands[[2]string{cmd, args[0]}]; command != nil {
			return command
		}
	}

	return commands[[2]string{cmd}]
}
