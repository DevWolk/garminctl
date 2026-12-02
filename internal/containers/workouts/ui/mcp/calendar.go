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
		Workout map[string]any `json:"workout" jsonschema:"the workout as Garmin Connect stores it"`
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
		Description: "Read one Garmin Connect workout with all its steps, as Connect stores it. Works without a watch.",
		Annotations: mcpx.ReadOnly("Read workout", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in idIn) (workoutDoc, error) {
		doc, err := (workouts.GetAction{Client: t.Client}).Run(ctx, in.ID)
		return workoutDoc{Workout: doc}, err
	}))
	srv.Narrow("workout_get", "The workout is too large to read whole; read its steps in Garmin Connect.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_update",
		Description: "Replace a Garmin Connect workout with a new spec, keeping its id, so its calendar entries stay. Check the spec with workout_preview first.",
		Annotations: mcpx.Writes("Update workout", true, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in updateIn) (workoutResult, error) {
		spec, err := in.Spec.spec()
		if err != nil {
			return workoutResult{}, err
		}

		wk, err := (workouts.UpdateAction{Client: t.Client}).Run(ctx, in.ID, &spec)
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
		s, err := (workouts.ScheduleAction{Client: t.Client}).Schedule(ctx, in.ID, in.Date)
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
		s, err := (workouts.ScheduleAction{Client: t.Client}).Reschedule(ctx, in.ScheduleID, in.Date)
		return scheduleResult{Scheduled: s}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_unschedule",
		Description: "Remove a workout from the Garmin Connect calendar; the workout stays in the library. Without confirm it only describes the entry; with confirm=true it is removed.",
		Annotations: mcpx.Writes("Unschedule workout", true, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in scheduleIDIn) (scheduleResult, error) {
		action := workouts.ScheduleAction{Client: t.Client}

		s, err := action.Get(ctx, in.ScheduleID)
		if err != nil {
			return scheduleResult{}, err
		}

		if !in.Confirm {
			return scheduleResult{WouldRemove: s, Note: confirmNote}, nil
		}

		if err := action.Unschedule(ctx, in.ScheduleID); err != nil {
			return scheduleResult{}, err
		}

		return scheduleResult{Removed: s}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "workout_send_scheduled",
		Description: "Ask Garmin Connect to queue the scheduled workouts for the account's watches. cloud_sync then downloads them to the watch.",
		Annotations: mcpx.Writes("Send scheduled workouts", false, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, _ empty) (sentResult, error) {
		if err := (workouts.ScheduleAction{Client: t.Client}).SendToDevices(ctx); err != nil {
			return sentResult{}, err
		}

		return sentResult{Note: "Queued in Garmin Connect; run cloud_sync with the watch connected to download them."}, nil
	}))
}

// calendar reads the week or month the input names.
func (t *Tools) calendar(ctx context.Context, in calendarIn) (*workouts.Calendar, error) {
	action := workouts.CalendarAction{Client: t.Client}

	switch {
	case in.Week != "" && in.Month != "":
		return nil, errors.New("pass month or week, not both")
	case in.Week != "":
		day, err := time.Parse(time.DateOnly, in.Week)
		if err != nil {
			return nil, fmt.Errorf("week %q is not YYYY-MM-DD", in.Week)
		}

		return action.Week(ctx, day)
	case in.Month != "":
		m, err := time.Parse("2006-01", in.Month)
		if err != nil {
			return nil, fmt.Errorf("month %q is not YYYY-MM", in.Month)
		}

		return action.Month(ctx, m.Year(), int(m.Month()))
	default:
		now := time.Now()

		return action.Month(ctx, now.Year(), int(now.Month()))
	}
}
