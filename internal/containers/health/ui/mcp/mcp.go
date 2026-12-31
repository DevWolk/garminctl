// Package mcp adapts health Actions and shared activity jobs to typed tools.
package mcp

import (
	"context"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// defaultActivities is how many activities a list returns when nobody says.
const defaultActivities = 30

// Tools has the actions of the feature.
type Tools struct {
	Actions health.Actions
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
	Points int    `json:"points,omitempty" jsonschema:"also return at most this many points of the track, e.g. 200"`
}

type daysIn struct {
	Days int `json:"days,omitempty" jsonschema:"days including today; health_daily: default 14, at most 90; health_history: default 30, at most 366"`
}

type weightIn struct {
	Kg float64 `json:"kg" jsonschema:"body weight in kilograms"`
}

type extrasIn struct {
	Parts []string `json:"parts,omitempty" jsonschema:"which of fitness (default), records, badges and weight to return"`
}

type dayIn struct {
	Date    string   `json:"date" jsonschema:"YYYY-MM-DD"`
	Samples []string `json:"samples,omitempty" jsonschema:"also return the samples of these measures as [Unix ms, value]: heartRate, stress, bodyBattery, respiration, spo2, steps, sleep (0 deep, 1 light, 2 REM, 3 awake)"`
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
		Description: "List recorded activities, newest first, with time, sport, distance, calories and heart rate. from and to limit the days; total counts every match, also beyond limit. Call again while pending > 0. Use file with activity_detail.",
		Annotations: mcpx.ReadOnly("List activities", false),
	}, t.activities)
	srv.Narrow("activities_list", "Pass a smaller limit or a from/to day range.")
	srv.Narrow("activity_detail", "Pass fewer points.")
	srv.Narrow("health_history", "Pass fewer days.")
	srv.Narrow("health_daily", "Pass fewer days.")

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "activity_detail",
		Description: "One activity with its laps and strength sets; points adds the track (seconds, lat/lon, heart rate, speed, altitude).",
		Annotations: mcpx.ReadOnly("Activity detail", false),
	}, func(ctx context.Context, sess *watchsession.Session, in actIn) (*health.ActivityDetail, error) {
		return t.Actions.ReadActivity.Run(ctx, sess, in.File, in.Points)
	})

	t.registerExport(srv)
	t.registerConnect(srv)
	t.registerAnalysis(srv)

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_daily",
		Description: "Read daily health from Garmin Connect, including steps, heart rate, stress, sleep and calories. Makes one request per day; use health_history for longer ranges. Sign-in required.",
		Annotations: mcpx.ReadOnly("Daily health", true),
	}, func(ctx context.Context, in daysIn) (daysResult, error) {
		days, err := t.Actions.Daily.Run(ctx, in.Days)
		return daysResult{Days: days}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_history",
		Description: "Read up to a year of daily steps, distance, resting heart rate, stress, body battery and sleep from Garmin Connect. Excludes calories and intensity minutes. Sign-in required.",
		Annotations: mcpx.ReadOnly("Health history", true),
	}, func(ctx context.Context, in daysIn) (daysResult, error) {
		days, err := t.Actions.History.Run(ctx, in.Days)
		return daysResult{Days: days}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_extras",
		Description: "Read VO2 max, fitness age and HRV from Garmin Connect; parts asks for records, badges or a year of weigh-ins instead. Sign-in required.",
		Annotations: mcpx.ReadOnly("Fitness metrics", true),
	}, func(ctx context.Context, in extrasIn) (*health.Extras, error) {
		if len(in.Parts) == 0 {
			in.Parts = []string{health.ExtrasFitness}
		}

		return t.Actions.Extras.Run(ctx, in.Parts...)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_log_weight",
		Description: "Record a manual weigh-in (kg, now) in Garmin Connect. Each call adds one entry.",
		Annotations: mcpx.Writes("Log weight", false, true),
	}, func(ctx context.Context, in weightIn) (weightResult, error) {
		if err := t.Actions.LogWeight.Run(ctx, in.Kg, time.Time{}); err != nil {
			return weightResult{}, err
		}

		return weightResult{OK: true, Kg: in.Kg}, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_day",
		Description: "Read one day from Garmin Connect: lowest, highest and average heart rate, stress and body battery, SpO2, respiration, steps, sleep stages and score, and water. samples adds the readings of a measure. Sign-in required.",
		Annotations: mcpx.ReadOnly("Intraday health", true),
	}, func(ctx context.Context, in dayIn) (*health.Day, error) {
		return t.Actions.Day.Run(ctx, in.Date, in.Samples...)
	})
	srv.Narrow("health_day", "Name fewer samples.")
}

func (t *Tools) activities(ctx context.Context, in actsIn) (*health.ActivityList, error) {
	from, to, err := health.DayRange(in.From, in.To)
	if err != nil {
		return nil, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = defaultActivities
	}

	return t.Actions.ListActivities.Run(ctx, health.ListQuery{From: from, To: to, Limit: limit})
}

// RegisterResources offers today's health as a resource.
func (t *Tools) RegisterResources(srv *mcpx.Server) {
	srv.AddResource(&mcp.Resource{
		URI:         "garminctl://health/today",
		Name:        "health-today",
		Title:       "Today's health",
		Description: "Today's steps, heart rate, stress, sleep and calories from Garmin Connect: one day of health_daily. Sign-in required.",
		MIMEType:    "application/json",
	}, func(ctx context.Context) (any, error) {
		return t.Actions.Daily.Run(ctx, 1)
	})
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "health" }
