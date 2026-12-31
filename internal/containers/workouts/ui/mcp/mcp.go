// Package mcp adapts workout Actions to the existing typed MCP tools.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Tools receives shared owners; it creates no watch or account session.
type Tools struct {
	Manager *watchsession.Manager
	Actions workouts.Actions
}
type empty struct{}

// workoutIn mirrors workouts.WorkoutSpec, whose steps hold steps. No schema can
// be inferred for that, and not every client follows a reference, so only the
// first level has one; spec refuses unknown fields and wrong types below it.
type workoutIn struct {
	Name        string   `json:"name" jsonschema:"workout name as it will appear on the watch"`
	Sport       string   `json:"sport" jsonschema:"running, cycling, swimming, walking, hiking, strength, cardio, hiit, yoga, pilates, mobility or other; walking and hiking only with workout_create local=true"`
	Description string   `json:"description,omitempty"`
	PoolLength  string   `json:"poolLength,omitempty" jsonschema:"swimming only: the pool, e.g. '25m', '50m' or '25yd'; the watch then counts lengths"`
	Steps       []stepIn `json:"steps" jsonschema:"the steps in order; a step is either one executable step or a repeat group (repeat > 0 with its own steps)"`
}

// stepIn is one executable step, with at most one end condition and an optional
// target, or a repeat group.
type stepIn struct {
	Type      string  `json:"type,omitempty" jsonschema:"warmup, cooldown, interval, recovery, rest, main or other"`
	Name      string  `json:"name,omitempty" jsonschema:"optional note the watch shows for the step, beside the exercise title when the step names an exercise"`
	Duration  string  `json:"duration,omitempty" jsonschema:"end after a time: '10:00', '90s', '10m', '1h30'"`
	Distance  string  `json:"distance,omitempty" jsonschema:"end after a distance: '400m', '2km', '1mi'"`
	Calories  int     `json:"calories,omitempty" jsonschema:"end after burning this many kcal"`
	Reps      int     `json:"reps,omitempty" jsonschema:"end after this many repetitions; strength, cardio, hiit, yoga, pilates and mobility workouts only"`
	Lap       bool    `json:"lap,omitempty" jsonschema:"end with the lap button, as a step does that names no end"`
	Target    string  `json:"target,omitempty" jsonschema:"'hr 140-160', 'hr zone 3', 'pace 4:30-4:45' (min/km; min/100m in a swimming workout), 'speed 10-12' (km/h), 'cadence 170-180' or 'power 200-250'"`
	SendOff   string  `json:"sendOff,omitempty" jsonschema:"rest step of a swim: end the rest this long after the step before it began, '2:00'"`
	Stroke    string  `json:"stroke,omitempty" jsonschema:"swimming only: any, freestyle, backstroke, breaststroke, butterfly, drill, mixed, medley, 'medley by round' or 'reverse medley by round'"`
	Drill     string  `json:"drill,omitempty" jsonschema:"swimming only: kick, pull or drill"`
	Equipment string  `json:"equipment,omitempty" jsonschema:"swimming only: fins, kickboard, paddles, 'pull buoy' or snorkel"`
	WeightKg  float64 `json:"weightKg,omitempty" jsonschema:"the weight to lift in kilograms, up to 650; the same sports as reps"`
	Exercise  string  `json:"exercise,omitempty" jsonschema:"a CATEGORY/NAME id from workout_exercises, e.g. POSE/DOWNWARD_FACING_DOG; the watch titles the step with the exercise and, on a model with muscle maps, shows its muscles; only in strength, cardio, hiit, yoga, pilates and mobility workouts"`

	Repeat int              `json:"repeat,omitempty" jsonschema:"makes a step with steps a group and says how often it runs, 1 for once; a group has nothing else"`
	Steps  []map[string]any `json:"steps,omitempty" jsonschema:"the steps of a repeat group, with the same fields as this step; groups nest three deep at most"`
}

// maxExercises bounds one workout_exercises answer; a query narrows it and
// offset reads on.
const maxExercises = 100

type exercisesIn struct {
	Query   string `json:"query,omitempty" jsonschema:"words to find in the exercise id or title, e.g. 'downward dog', 'clam', 'hamstring stretch'; empty lists everything"`
	Catalog string `json:"catalog,omitempty" jsonschema:"limit to one Garmin Connect list: yoga, pilates, mobility or strength (also used for cardio and HIIT); empty searches all"`
	Muscle  string `json:"muscle,omitempty" jsonschema:"limit to exercises with this primary muscle: abductors, abs, adductors, biceps, calves, chest, forearm, glutes, hamstrings, hips, lats, lower back, obliques, quads, shoulders, traps or triceps"`
	Offset  int    `json:"offset,omitempty" jsonschema:"skip this many matches; use it to read past the first 100"`
}

type exercisesResult struct {
	Exercises []workouts.Exercise `json:"exercises" jsonschema:"up to 100 matches from offset, ordered by id"`
	Total     int                 `json:"total" jsonschema:"number of matches before offset and the 100 limit"`
	Truncated bool                `json:"truncated,omitempty" jsonschema:"true when matches remain after these; call again with offset raised by 100"`
}

// spec converts the input to the core's recursive form.
func (w workoutIn) spec() (workouts.WorkoutSpec, error) {
	return converted[workouts.WorkoutSpec](w)
}

// converted copies matching JSON fields without duplicating the field mapping. A
// field that T lacks is an error.
func converted[T any](from any) (T, error) {
	var out T

	b, err := json.Marshal(from)
	if err != nil {
		return out, err
	}

	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	err = dec.Decode(&out)

	return out, err
}

type wkIn struct {
	Spec  workoutIn `json:"spec" jsonschema:"the workout: name, sport and steps"`
	Local bool      `json:"local,omitempty" jsonschema:"skip Garmin Connect: write the workout FIT straight into GARMIN/NewFiles (works without sign-in; the workout will not appear in Connect)"`
}

type wkSendIn struct {
	ID int64 `json:"id" jsonschema:"workout id from workouts_list"`
}

type wkDeleteIn struct {
	ID      int64 `json:"id" jsonschema:"workout id from workouts_list"`
	Confirm bool  `json:"confirm,omitempty" jsonschema:"true deletes the workout from Garmin Connect; without it the tool only names the workout"`
}

type deleteResult struct {
	Deleted     *workouts.CloudWorkout `json:"deleted,omitempty"`
	WouldDelete *workouts.CloudWorkout `json:"wouldDelete,omitempty"`
	Note        string                 `json:"note"`
}

type previewIn struct {
	Spec workoutIn `json:"spec" jsonschema:"the workout: name, sport and steps"`
}

type workoutsResult struct {
	Workouts []workouts.CloudWorkout `json:"workouts"`
}

type pulledResult struct {
	Pulled    []workouts.PulledFile `json:"pulled"`
	SendError string                `json:"sendError,omitempty" jsonschema:"why the delivery ended early; pulled lists what was tried before"`
}

type workoutResult struct {
	Workout   *workouts.CloudWorkout `json:"workout,omitempty"`
	Pulled    []workouts.PulledFile  `json:"pulled,omitempty"`
	SendError string                 `json:"sendError,omitempty" jsonschema:"why the delivery failed; pulled lists what was tried before"`
	Path      string                 `json:"path,omitempty"`
	Note      string                 `json:"note,omitempty"`
	Exercises []workouts.Exercise    `json:"exercises,omitempty" jsonschema:"the exercises the workout's steps show on the watch"`
}

// RegisterTools registers the workout tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workouts_list",
		Description: "List Garmin Connect workouts with id, name, sport and estimated duration. Use id with workout_send.",
		Annotations: mcpx.ReadOnly("List workouts", true),
	}, func(ctx context.Context, _ empty) (workoutsResult, error) {
		list, err := t.Actions.List.Run(ctx, 0) // default page
		return workoutsResult{Workouts: list}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_create",
		Description: "Create a workout in Garmin Connect and deliver it to a connected watch. sendError says why the delivery failed; the workout stays in Connect. When it is queued, cloud_sync delivers it later, otherwise workout_send. With local=true, save only to the watch. Unplug after delivery to load the workout. A step with an exercise id from workout_exercises is titled with that exercise on the watch.",
		Annotations: mcpx.Writes("Create workout", false, true),
	}, func(ctx context.Context, in wkIn) (workoutResult, error) {
		spec, err := in.Spec.spec()
		if err != nil {
			return workoutResult{}, err
		}

		if in.Local {
			p, err := t.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (string, error) {
				return t.Actions.WriteLocal.Run(ctx, sess, &spec)
			})
			if err != nil {
				return workoutResult{}, err
			}

			return workoutResult{Path: p, Note: "written to GARMIN/NewFiles; unplug the watch to see it", Exercises: spec.Exercises()}, nil
		}

		wk, err := t.Actions.Create.Run(ctx, &spec)
		if err != nil {
			return workoutResult{}, err
		}

		out := workoutResult{Workout: wk, Exercises: spec.Exercises()}

		pulled, err := t.Actions.Send.Run(ctx, wk.ID, wk.Name)
		if err != nil {
			out.SendError = err.Error()
		}

		out.Pulled = pulled

		return out, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_exercises",
		Description: "Find Garmin exercise ids for workout steps: yoga poses, Pilates moves, stretches and strength exercises, with the muscles each works. Put an id into a step's exercise field: the watch titles the step with the exercise and, on a model with muscle maps, shows its muscles. Returns up to 100 matches per call; total counts them all and offset reads the rest. Works without a watch.",
		Annotations: mcpx.ReadOnly("Find workout exercises", false),
	}, func(_ context.Context, in exercisesIn) (exercisesResult, error) {
		found, err := t.Actions.FindExercises.Run(workouts.ExerciseQuery{Catalog: in.Catalog, Muscle: in.Muscle, Words: in.Query})
		if err != nil {
			return exercisesResult{}, err
		}

		if in.Offset < 0 {
			return exercisesResult{}, errors.New("offset must not be negative")
		}

		out := exercisesResult{Exercises: found[min(in.Offset, len(found)):], Total: len(found)}
		if len(out.Exercises) > maxExercises {
			out.Exercises, out.Truncated = out.Exercises[:maxExercises], true
		}

		return out, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_send",
		Description: "Queue a Garmin Connect workout and attempt USB delivery. Unplug after delivery to load it; sync later if only files marked as waited are returned, or none.",
		Annotations: mcpx.Writes("Send workout to watch", false, true),
	}, func(ctx context.Context, in wkSendIn) (pulledResult, error) {
		pulled, err := t.Actions.Send.Run(ctx, in.ID, "")
		out := pulledResult{Pulled: pulled}

		if len(pulled) > 0 && err != nil { // returned as an error, it would hide what was written
			out.SendError, err = err.Error(), nil
		}

		return out, err
	})

	t.registerReview(srv)
	t.registerCalendar(srv)
	t.registerPlans(srv)
}

// registerReview adds the tools that check a workout before creating it and
// delete one after.
func (t *Tools) registerReview(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_preview",
		Description: "Check a workout for Garmin Connect without creating it: returns its steps with the times and distances as garminctl reads them, the estimated time and the exercises the watch shows. Works without a watch or sign-in.",
		Annotations: mcpx.ReadOnly("Preview workout", false),
	}, func(_ context.Context, in previewIn) (previewOut, error) {
		spec, err := in.Spec.spec()
		if err != nil {
			return previewOut{}, err
		}

		preview, err := t.Actions.Create.Preview(spec)
		if err != nil {
			return previewOut{}, err
		}

		return converted[previewOut](preview)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_delete",
		Description: "Delete a workout from Garmin Connect. Without confirm it only names the workout; with confirm=true it is deleted. A copy already on the watch stays until the watch syncs.",
		Annotations: mcpx.Writes("Delete workout", true, true),
	}, func(ctx context.Context, in wkDeleteIn) (deleteResult, error) {
		wk, err := t.Actions.Delete.Preview(ctx, in.ID)
		if err != nil {
			return deleteResult{}, err
		}

		if !in.Confirm {
			return deleteResult{WouldDelete: wk, Note: mcpx.NothingDeleted}, nil
		}

		if err := t.Actions.Delete.Run(ctx, in.ID); err != nil {
			return deleteResult{}, err
		}

		return deleteResult{Deleted: wk, Note: "Deleted from Garmin Connect."}, nil
	})
}

// RegisterPrompts adds the guided workout build.
func (t *Tools) RegisterPrompts(srv *mcpx.Server) {
	srv.AddPrompt(&mcp.Prompt{
		Name:        "build_workout",
		Title:       "Build and send a workout",
		Description: "Turn a description into a workout, check it, create it in Garmin Connect and put it on the watch.",
		Arguments:   []*mcp.PromptArgument{{Name: "description", Description: "the workout in the user's words", Required: true}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		text := "Build a workout: " + req.Params.Arguments["description"] + `

1. Choose the sport and write the steps: warmup, intervals or repeat groups (up to three deep), cooldown. Each step ends on a time, distance, calories, reps or the lap button; a rest in a swim may end at a sendOff. For a swim give poolLength, and stroke, drill and equipment where the user names them.
2. For strength, cardio, HIIT, yoga, Pilates or mobility steps, find exercise ids with workout_exercises and put them in the steps; a set takes reps and weightKg.
3. Call workout_preview and show the user the steps; fix what the preview refuses. Garmin Connect has no walking or hiking workouts: for those, skip the preview and use local=true in the next step.
4. After the user agrees, call workout_create. It creates the workout in Garmin Connect and delivers it to a connected watch; local=true writes it to the watch only. When sendError says why the delivery failed, the workout is in Garmin Connect: ask the user to connect the watch, then call cloud_sync when the workout is queued, otherwise workout_send.
5. After the delivery ask the user to unplug the watch to load the workout.`

		return &mcp.GetPromptResult{
			Description: "Build and send a workout",
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
		}, nil
	}, "workout_exercises", "workout_preview", "workout_create")
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "workouts" }
