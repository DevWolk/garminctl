// Package mcp offers the health actions as tools.
package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

// Tools has the actions of the feature.
type Tools struct {
	Actions health.Actions
}

type (
	empty  struct{}
	daysIn struct {
		Days int `json:"days,omitempty" jsonschema:"days including today; health_daily: default 14, at most 90; health_history: default 30, at most 366"`
	}
	weightIn struct {
		Kg float64 `json:"kg" jsonschema:"body weight in kilograms"`
	}
	extrasIn struct {
		Parts []string `json:"parts,omitempty" jsonschema:"which of fitness (default), records, badges and weight to return"`
	}
	dayIn struct {
		Date    string   `json:"date" jsonschema:"YYYY-MM-DD"`
		Samples []string `json:"samples,omitempty" jsonschema:"also return the samples of these measures as [Unix ms, value]: heartRate, stress, bodyBattery, respiration, spo2, steps, sleep (0 deep, 1 light, 2 REM, 3 awake)"`
	}
	daysResult struct {
		Days []health.DailyHealth `json:"days"`
	}
	weightResult struct {
		OK bool    `json:"ok"`
		Kg float64 `json:"kg"`
	}
	hydrationIn struct {
		ML   float64 `json:"ml" jsonschema:"water in millilitres to add; negative takes it away"`
		Date string  `json:"date,omitempty" jsonschema:"YYYY-MM-DD; default today"`
	}
	weightDeleteIn struct {
		Date    string `json:"date" jsonschema:"day of the entry, YYYY-MM-DD"`
		ID      int64  `json:"id,omitempty" jsonschema:"entry id from the preview; may be left out when the day has one entry"`
		Confirm bool   `json:"confirm,omitempty" jsonschema:"true deletes the entry; without it the tool lists the day's entries"`
	}
	weightDeleteResult struct {
		Deleted     *health.WeighIn  `json:"deleted,omitempty"`
		WouldDelete *health.WeighIn  `json:"wouldDelete,omitempty"`
		Entries     []health.WeighIn `json:"entries,omitempty"`
		Note        string           `json:"note"`
	}
	goalsIn struct {
		Status string `json:"status,omitempty" jsonschema:"active (default), future or past"`
	}
	goalsResult struct {
		Goals []any `json:"goals"`
	}
)

// RegisterTools adds the health tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	srv.Narrow("health_history", "Pass fewer days.")
	srv.Narrow("health_daily", "Pass fewer days.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_daily",
		Description: "Read daily health from Garmin Connect, including steps, heart rate, stress, sleep and calories. Makes one request per day; use health_history for longer ranges. Sign-in required.",
		Annotations: mcpx.ReadOnly("Daily health", mcpx.Online),
	}, func(ctx context.Context, in daysIn) (daysResult, error) {
		days, err := t.Actions.Daily.Run(ctx, in.Days)
		return daysResult{Days: days}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_history",
		Description: "Read up to a year of daily steps, distance, resting heart rate, stress, body battery and sleep from Garmin Connect. Excludes calories and intensity minutes. Sign-in required.",
		Annotations: mcpx.ReadOnly("Health history", mcpx.Online),
	}, func(ctx context.Context, in daysIn) (daysResult, error) {
		days, err := t.Actions.History.Run(ctx, in.Days)
		return daysResult{Days: days}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_extras",
		Description: "Read VO2 max, fitness age and HRV from Garmin Connect; parts asks for records, badges or a year of weigh-ins instead. Sign-in required.",
		Annotations: mcpx.ReadOnly("Fitness metrics", mcpx.Online),
	}, func(ctx context.Context, in extrasIn) (*health.Extras, error) {
		if len(in.Parts) == 0 {
			in.Parts = []string{health.ExtrasFitness}
		}

		return t.Actions.Extras.Run(ctx, in.Parts...)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_log_weight",
		Description: "Record a manual weigh-in (kg, now) in Garmin Connect. Each call adds one entry.",
		Annotations: mcpx.Writes("Log weight", mcpx.Online),
	}, func(ctx context.Context, in weightIn) (weightResult, error) {
		if err := t.Actions.LogWeight.Run(ctx, in.Kg); err != nil {
			return weightResult{}, err
		}

		return weightResult{OK: true, Kg: in.Kg}, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_day",
		Description: "Read one day from Garmin Connect: lowest, highest and average heart rate, stress and body battery, SpO2, respiration, steps, sleep stages and score, and water. samples adds the readings of a measure. Sign-in required.",
		Annotations: mcpx.ReadOnly("Intraday health", mcpx.Online),
	}, func(ctx context.Context, in dayIn) (*health.Day, error) {
		return t.Actions.Day.Run(ctx, in.Date, in.Samples...)
	})
	srv.Narrow("health_day", "Name fewer samples.")

	t.registerAccount(srv)
}

// registerAccount adds the tools for water, weight entries, goals and challenges.
func (t *Tools) registerAccount(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_log_hydration",
		Description: "Add water (ml) to a day's intake in Garmin Connect; a negative amount takes it away. Returns the day's new total.",
		Annotations: mcpx.Writes("Log water", mcpx.Online),
	}, func(ctx context.Context, in hydrationIn) (*health.Hydration, error) {
		return t.Actions.LogHydration.Run(ctx, in.ML, in.Date)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_delete_weight",
		Description: "Delete a weight entry from Garmin Connect, such as one health_log_weight added by mistake. Without confirm it lists the day's entries; with confirm=true it deletes the one named by id.",
		Annotations: mcpx.Writes("Delete weight entry", mcpx.Destructive, mcpx.Online),
	}, func(ctx context.Context, in weightDeleteIn) (weightDeleteResult, error) {
		if !in.Confirm {
			w, list, err := t.Actions.DeleteWeighIn.Preview(ctx, in.Date, in.ID)
			if err != nil && list == nil {
				return weightDeleteResult{}, err
			}

			note := mcpx.NothingDeleted
			if err != nil {
				note = "Nothing was deleted. " + err.Error() + "."
			}

			return weightDeleteResult{WouldDelete: w, Entries: list, Note: note}, nil
		}

		w, err := t.Actions.DeleteWeighIn.Run(ctx, in.Date, in.ID)
		if err != nil {
			return weightDeleteResult{}, err
		}

		return weightDeleteResult{Deleted: w, Note: "Deleted from Garmin Connect."}, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_goals",
		Description: "List Garmin Connect goals that are active, future or past, with Connect's own fields. Sign-in required.",
		Annotations: mcpx.ReadOnly("Goals", mcpx.Online),
	}, func(ctx context.Context, in goalsIn) (goalsResult, error) {
		goals, err := t.Actions.Goals.Run(ctx, in.Status)

		return goalsResult{Goals: goals}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_challenges",
		Description: "List Garmin Connect badge challenges (in progress, available, completed), ad hoc challenges (in progress, past) and virtual challenges in progress. unit applies to progress and target; premium needs Garmin Connect+. Sign-in required.",
		Annotations: mcpx.ReadOnly("Challenges", mcpx.Online),
	}, func(ctx context.Context, _ empty) (*health.Challenges, error) {
		return t.Actions.Challenges.Run(ctx)
	})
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
