// Package mcp adapts health Actions and shared activity jobs to typed tools.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultActivities = 30
	defaultPoints     = 200
)

// Tools borrows one process's owners and caller-scoped account policy.
type Tools struct {
	Manager     *watchsession.Manager
	Profile     *fit.Profile
	Activities  *health.ActivityCoordinator
	AccessFor   func(*watchsession.Session) health.AccountAccess
	BindContext func(context.Context) (context.Context, context.CancelFunc)
}
type (
	empty  struct{}
	actsIn struct {
		Limit int    `json:"limit,omitempty" jsonschema:"how many of the newest matching activities to return (default 30)"`
		From  string `json:"from,omitempty" jsonschema:"first day to include, YYYY-MM-DD in the computer's time zone"`
		To    string `json:"to,omitempty" jsonschema:"last day to include, YYYY-MM-DD in the computer's time zone"`
	}
)

type actIn struct {
	File   string `json:"file" jsonschema:"activity file name from activities_list"`
	Points int    `json:"points,omitempty" jsonschema:"max track points to include (default 200; a negative value keeps laps only)"`
}

type daysIn struct {
	Days int `json:"days,omitempty" jsonschema:"days including today; default 14 for health_daily, 30 for health_history"`
}

type weightIn struct {
	Kg float64 `json:"kg" jsonschema:"body weight in kilograms"`
}

type dayIn struct {
	Date string `json:"date" jsonschema:"YYYY-MM-DD"`
}

type daysResult struct {
	Days []health.DailyHealth `json:"days"`
}

type weightResult struct {
	OK bool    `json:"ok"`
	Kg float64 `json:"kg"`
}

// RegisterTools adds the health tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activities_list",
		Description: "List recorded activities, newest first, with time, sport, distance, calories and heart rate. from and to limit the days. Call again while pending > 0. Use file with activity_detail.",
		Annotations: mcpx.ReadOnly("List activities", false),
	}, t.activitiesTool())
	srv.Narrow("activities_list", "Pass a smaller limit or a from/to day range.")
	srv.Narrow("activity_detail", "Pass fewer points, or points=-1 for laps only.")
	srv.Narrow("health_history", "Pass fewer days.")
	srv.Narrow("health_daily", "Pass fewer days.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_detail",
		Description: "One activity with laps and a downsampled track (time, lat/lon, heart rate, speed, altitude).",
		Annotations: mcpx.ReadOnly("Activity detail", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in actIn) (*health.ActivityDetail, error) {
		n := in.Points
		if n == 0 {
			n = defaultPoints
		}

		d, err := (health.ReadActivityAction{Profile: t.Profile}).Run(ctx, lease.Session(), in.File, n)
		if err != nil {
			return nil, err
		}

		if in.Points < 0 {
			d.Points = nil
		}

		return d, nil
	}))

	t.registerExport(srv)
	t.registerConnect(srv)

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_daily",
		Description: "Read daily health from Garmin Connect, including steps, heart rate, stress, sleep and calories. Makes one request per day; use health_history for longer ranges. Sign-in required.",
		Annotations: mcpx.ReadOnly("Daily health", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in daysIn) (daysResult, error) {
		days, err := (health.DailyAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Days)
		return daysResult{Days: days}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_history",
		Description: "Read up to a year of daily steps, distance, resting heart rate, stress, body battery and sleep from Garmin Connect. Excludes calories and intensity minutes. Sign-in required.",
		Annotations: mcpx.ReadOnly("Health history", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in daysIn) (daysResult, error) {
		days, err := (health.HistoryAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Days)
		return daysResult{Days: days}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_extras",
		Description: "Read VO2 max, fitness age, HRV, records, badges and weight history from Garmin Connect. Sign-in required.",
		Annotations: mcpx.ReadOnly("Fitness metrics", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*health.Extras, error) {
		return (health.ExtrasAction{Access: t.AccessFor(lease.Session())}).Run(ctx)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_log_weight",
		Description: "Record a manual weigh-in (kg, now) in Garmin Connect. Each call adds one entry.",
		Annotations: mcpx.Writes("Log weight", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in weightIn) (weightResult, error) {
		if err := (health.LogWeightAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Kg, time.Time{}); err != nil {
			return weightResult{}, err
		}

		return weightResult{OK: true, Kg: in.Kg}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_day",
		Description: "Read one day's heart rate, stress, body battery, SpO2, respiration and 15-minute step series ([Unix ms, value]), sleep stages, sleep score and water intake from Garmin Connect. Sign-in required.",
		Annotations: mcpx.ReadOnly("Intraday health", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in dayIn) (*health.DayDetail, error) {
		return (health.DayAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Date)
	}))
}

func (t *Tools) activitiesTool() mcp.ToolHandlerFor[actsIn, *health.ActivityList] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in actsIn) (*mcp.CallToolResult, *health.ActivityList, error) {
		if t.BindContext != nil {
			bound, cancel := t.BindContext(ctx)
			defer cancel()

			ctx = bound
		}

		from, to, err := dayRange(in.From, in.To)
		if err != nil {
			return nil, nil, err
		}

		list, err := t.Activities.Activities(ctx, false)
		if err != nil {
			return nil, nil, err
		}

		if !from.IsZero() || !to.IsZero() {
			list.Activities = slices.DeleteFunc(list.Activities, func(a health.ActivitySummary) bool {
				return (!from.IsZero() && a.Start.Before(from)) || (!to.IsZero() && !a.Start.Before(to))
			})
		}

		n := in.Limit
		if n <= 0 {
			n = defaultActivities
		}

		if len(list.Activities) > n {
			list.Activities = list.Activities[:n]
		}

		return nil, list, nil
	}
}

// dayRange turns from and to days into [start of from, start of the day after
// to) in the local time zone; an empty day leaves that side open.
func dayRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time

	if from != "" {
		d, err := time.ParseInLocation(time.DateOnly, from, time.Local)
		if err != nil {
			return start, end, fmt.Errorf("from %q is not a YYYY-MM-DD date", from)
		}

		start = d
	}

	if to != "" {
		d, err := time.ParseInLocation(time.DateOnly, to, time.Local)
		if err != nil {
			return start, end, fmt.Errorf("to %q is not a YYYY-MM-DD date", to)
		}

		end = d.AddDate(0, 0, 1)
	}

	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return start, end, errors.New("from is after to")
	}

	return start, end, nil
}

// RegisterResources offers today's health as a resource.
func (t *Tools) RegisterResources(srv *mcpx.Server) {
	srv.AddResource(&mcp.Resource{
		URI:         "garminctl://health/today",
		Name:        "health-today",
		Title:       "Today's health",
		Description: "Today's steps, heart rate, stress, sleep and calories from Garmin Connect, as health_daily returns them for one day. Sign-in required.",
		MIMEType:    "application/json",
	}, mcpx.ResourceWithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		return (health.DailyAction{Access: t.AccessFor(lease.Session())}).Run(ctx, 1)
	}))
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "health" }
