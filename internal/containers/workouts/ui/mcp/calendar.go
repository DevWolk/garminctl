package mcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

const confirmNote = "Nothing was changed. Ask the user, then call again with confirm=true."

type (
	idIn struct {
		ID int64 `json:"id" jsonschema:"workout id from workouts_list"`
	}
	workoutDoc struct {
		Workout workoutOut `json:"workout" jsonschema:"the workout; name, sport, description, poolLength and steps are the spec workout_update takes"`
	}
	// workoutOut leaves the steps without a schema of their own: it would
	// repeat the one of workout_update.
	workoutOut struct {
		ID           int64            `json:"id"`
		Name         string           `json:"name"`
		Sport        string           `json:"sport"`
		Description  string           `json:"description,omitempty"`
		PoolLength   string           `json:"poolLength,omitempty"`
		Steps        []map[string]any `json:"steps" jsonschema:"steps and repeat groups with the fields of spec.steps in workout_update; metres, kilograms, paces to the second"`
		EstimatedSec int              `json:"estimatedSec,omitempty"`
		Provider     string           `json:"provider,omitempty" jsonschema:"who made a workout from Garmin's library"`
		Updated      string           `json:"updated,omitempty" jsonschema:"YYYY-MM-DD"`
		LeftOut      []string         `json:"leftOut,omitempty" jsonschema:"what Garmin Connect stores and a spec cannot say; workout_update would drop it"`
	}
	updateIn struct {
		ID   int64     `json:"id" jsonschema:"workout id from workouts_list"`
		Spec workoutIn `json:"spec" jsonschema:"the whole new workout: name, sport and steps; it replaces the old one"`
	}
	calendarIn struct {
		Month string `json:"month,omitempty" jsonschema:"YYYY-MM; default the current month"`
		Week  string `json:"week,omitempty" jsonschema:"YYYY-MM-DD: return the Monday-to-Sunday week holding this day instead of a month"`
	}
	scheduleIn struct {
		ID   int64  `json:"id" jsonschema:"workout id from workouts_list"`
		Date string `json:"date" jsonschema:"YYYY-MM-DD"`
	}
	scheduleIDIn struct {
		ScheduleID int64 `json:"scheduleId" jsonschema:"scheduleId from workout_schedule, or the id of a workout item in workout_calendar"`
		Confirm    bool  `json:"confirm,omitempty" jsonschema:"true removes the entry; without it the tool only describes it"`
	}
	rescheduleIn struct {
		ScheduleID int64  `json:"scheduleId" jsonschema:"scheduleId from workout_schedule, or the id of a workout item in workout_calendar"`
		Date       string `json:"date" jsonschema:"the new day, YYYY-MM-DD"`
	}
	scheduleResult struct {
		Scheduled   *workouts.Scheduled `json:"scheduled,omitempty"`
		Removed     *workouts.Scheduled `json:"removed,omitempty"`
		WouldRemove *workouts.Scheduled `json:"wouldRemove,omitempty"`
		Note        string              `json:"note,omitempty"`
	}
	sentResult struct {
		Note string `json:"note"`
	}
)

// registerCalendar adds the tools that read and change workouts and the
// calendar in Garmin Connect. None needs the watch.
func (t *Tools) registerCalendar(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_get",
		Description: "Read one Garmin Connect workout with all its steps, in the form workout_update takes. leftOut names what that form cannot hold. Works without a watch.",
		Annotations: mcpx.ReadOnly("Read workout", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in idIn) (workoutDoc, error) {
		w, err := t.Actions.Get.Run(ctx, in.ID)
		if err != nil {
			return workoutDoc{}, err
		}

		var out workoutDoc

		return out, convert(w, &out.Workout)
	}))
	srv.Narrow("workout_get", "The workout is too large to read whole; read its steps in Garmin Connect.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_update",
		Description: "Replace a Garmin Connect workout with a new spec, keeping its id, so its calendar entries stay. It drops what workout_get lists in leftOut. Check the spec with workout_preview first.",
		Annotations: mcpx.Writes("Update workout", true, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in updateIn) (workoutResult, error) {
		spec, err := in.Spec.spec()
		if err != nil {
			return workoutResult{}, err
		}

		wk, err := t.Actions.Update.Run(ctx, in.ID, &spec)
		if err != nil {
			return workoutResult{}, err
		}

		return workoutResult{Workout: wk, Exercises: stepExercises(&spec)}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_calendar",
		Description: "List the Garmin Connect calendar of a month or a week: scheduled workouts, activities, events and notes. Works without a watch.",
		Annotations: mcpx.ReadOnly("Workout calendar", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in calendarIn) (*workouts.Calendar, error) {
		return t.calendar(ctx, in)
	}))
	srv.Narrow("workout_calendar", "Pass week instead of month.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_schedule",
		Description: "Put a Garmin Connect workout on a calendar day and return its scheduleId. If the workout is already on that day, nothing is added and the calendar entry is returned. workout_send_scheduled and cloud_sync bring scheduled workouts to the watch.",
		Annotations: mcpx.Writes("Schedule workout", false, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in scheduleIn) (scheduleResult, error) {
		s, err := t.Actions.Schedule.Run(ctx, in.ID, in.Date)
		if err != nil {
			return scheduleResult{}, err
		}

		out := scheduleResult{Scheduled: s}
		if s.Existing {
			out.Note = "The workout was already on that day; nothing was added."
		}

		return out, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_reschedule",
		Description: "Move a calendar entry of a workout to another day, keeping its scheduleId.",
		Annotations: mcpx.Writes("Reschedule workout", false, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in rescheduleIn) (scheduleResult, error) {
		s, err := t.Actions.Reschedule.Run(ctx, in.ScheduleID, in.Date)
		return scheduleResult{Scheduled: s}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_unschedule",
		Description: "Remove a workout from the Garmin Connect calendar; the workout stays in the library. Without confirm it only describes the entry; with confirm=true it is removed.",
		Annotations: mcpx.Writes("Unschedule workout", true, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in scheduleIDIn) (scheduleResult, error) {
		s, err := t.Actions.Unschedule.Preview(ctx, in.ScheduleID)
		if err != nil {
			return scheduleResult{}, err
		}

		if !in.Confirm {
			return scheduleResult{WouldRemove: s, Note: confirmNote}, nil
		}

		if err := t.Actions.Unschedule.Run(ctx, in.ScheduleID); err != nil {
			return scheduleResult{}, err
		}

		return scheduleResult{Removed: s}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_send_scheduled",
		Description: "Ask Garmin Connect to queue the scheduled workouts for the account's watches. cloud_sync then downloads them to the watch.",
		Annotations: mcpx.Writes("Send scheduled workouts", false, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, _ empty) (sentResult, error) {
		if err := t.Actions.SendScheduled.Run(ctx); err != nil {
			return sentResult{}, err
		}

		return sentResult{Note: "Queued in Garmin Connect; run cloud_sync with the watch connected to download them."}, nil
	}))
}

// calendar reads the week or month the input names.
func (t *Tools) calendar(ctx context.Context, in calendarIn) (*workouts.Calendar, error) {
	switch {
	case in.Week != "" && in.Month != "":
		return nil, errors.New("pass month or week, not both")
	case in.Week != "":
		day, err := time.Parse(time.DateOnly, in.Week)
		if err != nil {
			return nil, fmt.Errorf("week %q is not YYYY-MM-DD", in.Week)
		}

		return t.Actions.Week.Run(ctx, day)
	case in.Month != "":
		m, err := time.Parse("2006-01", in.Month)
		if err != nil {
			return nil, fmt.Errorf("month %q is not YYYY-MM", in.Month)
		}

		return t.Actions.Month.Run(ctx, m.Year(), int(m.Month()))
	default:
		now := time.Now()

		return t.Actions.Month.Run(ctx, now.Year(), int(now.Month()))
	}
}
