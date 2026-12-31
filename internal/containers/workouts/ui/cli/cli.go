// Package cli offers the workouts on the command line.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions workouts.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "workouts", Help: "workouts stored in Garmin Connect", Run: (*Commands).list},
		{Name: "workouts create", Args: "[-send] [-local] FILE.json", Help: "save in Connect; -send attempts USB delivery, -local saves only to the watch", Run: (*Commands).create},
		{Name: "workouts send", Args: "ID", Help: "send an existing Connect workout to the watch", Run: (*Commands).send},
		{Name: "workouts rm", Args: "ID", Help: "delete a workout from Garmin Connect", Run: (*Commands).remove},
		{Name: "workouts exercises", Args: "[-catalog LIST] [-muscle MUSCLE] [WORDS...]", Help: "exercise ids for workout steps, with their muscles", Run: (*Commands).exercises},
	}
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	list, err := c.Actions.List.Run(ctx, 0) // default page
	if err != nil {
		return err
	}

	return c.Print(list, func() {
		for _, w := range list {
			c.Out.Printf("%-12d %-32s %-10s %8s %s\n", w.ID, trunc(w.Name, 32), w.Sport, formatDuration(float64(w.Duration)), w.Updated)
		}
	})
}

func (c *Commands) create(ctx context.Context, line *clix.Line) error {
	send := line.Bool("send", false, "send to the watch through Garmin Connect")
	local := line.Bool("local", false, "save only to the watch, without Garmin Connect")

	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	b, err := os.ReadFile(words[0])
	if err != nil {
		return err
	}

	var spec workouts.WorkoutSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		return refusal.Invalidf("spec: %w", err)
	}

	if *local {
		return c.writeLocal(ctx, &spec)
	}

	if *send { // without a watch nothing is saved, so a repeated command makes no second workout
		if _, err := c.Manager.Connect(ctx); err != nil {
			return err
		}
	}

	wk, err := c.Actions.Create.Run(ctx, &spec)
	if err != nil {
		return err
	}

	c.Out.Printf("saved in Garmin Connect as workout %d\n", wk.ID)
	c.printExercises(&spec)

	if !*send {
		return nil
	}

	return c.deliver(ctx, wk.ID, wk.Name)
}

func (c *Commands) writeLocal(ctx context.Context, spec *workouts.WorkoutSpec) error {
	p, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (string, error) {
		return c.Actions.WriteLocal.Run(ctx, sess, spec)
	})
	if err != nil {
		return err
	}

	c.Out.Println("written to", p, "- unplug the watch to load the workout")
	c.printExercises(spec)

	return nil
}

// printExercises names the exercises the saved workout's steps show.
func (c *Commands) printExercises(spec *workouts.WorkoutSpec) {
	for _, e := range spec.Exercises() {
		c.Out.Printf("exercise: %s  %s  %s\n", e.ID, e.Title, strings.Join(workouts.MuscleNames(e.Muscles), ", "))
	}
}

func (c *Commands) send(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	return c.deliver(ctx, id, "")
}

// deliver queues a workout and prints what Connect wrote to the watch after that.
func (c *Commands) deliver(ctx context.Context, id int64, name string) error {
	pulled, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]workouts.PulledFile, error) {
		return c.Actions.Send.Run(ctx, sess, id, name)
	})

	for _, p := range pulled {
		if p.Error != "" {
			c.Out.Println("delivery failed:", p.Error)
		} else {
			c.Out.Println("written to the watch:", p.Path)
		}
	}

	if err != nil {
		return err
	}

	if written, _ := workouts.Written(pulled); written == 0 {
		c.Out.Println("queued for the watch; sync later")
	}

	return nil
}

func (c *Commands) remove(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	id, err := clix.ID(words[0])
	if err != nil {
		return err
	}

	wk, err := c.Actions.Delete.Preview(ctx, id)
	if err != nil {
		return err
	}

	if err := c.Actions.Delete.Run(ctx, id); err != nil {
		return err
	}

	return c.Print(wk, func() { c.Out.Printf("deleted workout %d %s from Garmin Connect\n", wk.ID, wk.Name) })
}

// exercises needs neither the watch nor Garmin Connect.
func (c *Commands) exercises(_ context.Context, line *clix.Line) error {
	catalog := line.String("catalog", "", "only one Garmin Connect `LIST`: yoga, pilates, mobility or strength")
	muscle := line.String("muscle", "", "only exercises with this primary `MUSCLE`, such as glutes or shoulders")

	words, err := line.Read(0, clix.Any)
	if err != nil {
		return err
	}

	found, err := c.Actions.FindExercises.Run(workouts.ExerciseQuery{Catalog: *catalog, Muscle: *muscle, Words: strings.Join(words, " ")})
	if err != nil {
		return err
	}

	return c.Print(found, func() {
		for _, e := range found {
			c.Out.Printf("%-48s %-36s %-24s %s\n", e.ID, e.Title, strings.Join(e.Catalogs, ","), strings.Join(workouts.MuscleNames(e.Muscles), ", "))
		}
	})
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}

	return string(r[:n-1]) + "…"
}

func formatDuration(sec float64) string {
	s := int(sec + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}

	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
