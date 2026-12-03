package mcp

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

type (
	plansIn struct {
		Date string `json:"date,omitempty" jsonschema:"YYYY-MM-DD; default today"`
	}
	plansResult struct {
		Plans []workouts.Plan `json:"plans"`
	}
	planIn struct {
		PlanID int64 `json:"planId" jsonschema:"trainingPlanId from training_plans or training_plan_search"`
	}
	planTasks struct {
		Tasks any `json:"tasks" jsonschema:"the plan's workouts as Garmin Connect sends them"`
	}
	planSearchIn struct {
		Start int `json:"start,omitempty" jsonschema:"first result, from 1 (default 1)"`
		Limit int `json:"limit,omitempty" jsonschema:"how many plans, up to 100 (default 20)"`
	}
	planScheduleIn struct {
		PlanID int64  `json:"planId" jsonschema:"trainingPlanId from training_plan_search"`
		Date   string `json:"date" jsonschema:"the plan's first day, YYYY-MM-DD"`
	}
	planScheduled struct {
		Plan workouts.Plan `json:"plan" jsonschema:"the started plan; trainingPlanId is the id for training_plan_tasks and training_plan_remove"`
		Note string        `json:"note"`
	}
	planRemoveIn struct {
		PlanID  int64 `json:"planId" jsonschema:"trainingPlanId from training_plans"`
		Confirm bool  `json:"confirm,omitempty" jsonschema:"true removes the plan from the calendar; without it the tool only names it"`
	}
	planRemoved struct {
		Removed     int64  `json:"removed,omitempty"`
		WouldRemove int64  `json:"wouldRemove,omitempty"`
		Note        string `json:"note"`
	}
)

// registerPlans adds the Garmin Connect training plan tools. None needs the
// watch.
func (t *Tools) registerPlans(srv *mcpx.Server) {
	plans := func() workouts.PlansAction { return workouts.PlansAction{Client: t.Client} }

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_plans",
		Description: "List the Garmin Connect training plans active on a day. Works without a watch.",
		Annotations: mcpx.ReadOnly("Active training plans", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in plansIn) (plansResult, error) {
		date := in.Date
		if date == "" {
			date = time.Now().Format(time.DateOnly)
		}

		list, err := plans().Active(ctx, date)

		return plansResult{Plans: list}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_plan_tasks",
		Description: "List the workouts of a Garmin Connect training plan.",
		Annotations: mcpx.ReadOnly("Training plan workouts", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in planIn) (planTasks, error) {
		tasks, err := plans().Tasks(ctx, in.PlanID)
		return planTasks{Tasks: tasks}, err
	}))
	srv.Narrow("training_plan_tasks", "The plan is too large to list whole; look at it in Garmin Connect.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_plan_search",
		Description: "Browse Garmin Connect's catalogue of training plans. Changes nothing.",
		Annotations: mcpx.ReadOnly("Find training plans", true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in planSearchIn) (plansResult, error) {
		limit := in.Limit
		if limit == 0 {
			limit = 20
		}

		list, err := plans().Search(ctx, in.Start, limit)

		return plansResult{Plans: list}, err
	}))
	srv.Narrow("training_plan_search", "Pass a smaller limit.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_plan_schedule",
		Description: "Start a catalogue training plan on a day; its workouts appear in the Garmin Connect calendar. garminctl never repeats the request on its own; check training_plans before calling it again.",
		Annotations: mcpx.Writes("Start training plan", false, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in planScheduleIn) (planScheduled, error) {
		plan, err := plans().Schedule(ctx, in.PlanID, in.Date)
		if err != nil {
			return planScheduled{}, err
		}

		return planScheduled{Plan: plan, Note: "Check the calendar with workout_calendar."}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_plan_remove",
		Description: "Remove a scheduled training plan from the Garmin Connect calendar. Without confirm it only names the plan; with confirm=true it is removed.",
		Annotations: mcpx.Writes("Remove training plan", true, true),
	}, mcpx.WithAccount(t.Manager, t.BindContext, func(ctx context.Context, in planRemoveIn) (planRemoved, error) {
		if !in.Confirm {
			return planRemoved{WouldRemove: in.PlanID, Note: confirmNote}, nil
		}

		if err := plans().Remove(ctx, in.PlanID); err != nil {
			return planRemoved{}, err
		}

		return planRemoved{Removed: in.PlanID, Note: "Removed from the calendar."}, nil
	}))
}
