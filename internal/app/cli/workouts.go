package cli

import (
	"context"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/containers/workouts"
	workoutscli "github.com/DevWolk/garminctl/internal/containers/workouts/ui/cli"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func (c *cli) workouts(ctx context.Context, sess *watchsession.Session, args []string) error {
	account := gc.New(gc.DefaultStorePath())
	command := &workoutscli.Command{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON, Actions: app.WorkoutActions(c.runtime, account)}

	return command.Run(ctx, sess, args)
}

// workoutExercises lists exercise ids for workout steps. It needs neither the
// watch nor the account.
func (c *cli) workoutExercises(args []string) error {
	command := &workoutscli.Command{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON, Actions: workouts.New(nil, nil)}

	return command.Exercises(args)
}

// workoutRemove deletes a Connect workout without opening the watch.
func (c *cli) workoutRemove(ctx context.Context, args []string) error {
	command := &workoutscli.Command{Out: c.out, ErrOut: c.errOut, JSON: c.asJSON, Actions: workouts.New(gc.New(gc.DefaultStorePath()), nil)}

	return command.Remove(ctx, args)
}
