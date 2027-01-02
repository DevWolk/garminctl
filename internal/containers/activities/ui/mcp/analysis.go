package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

type (
	historyIn struct {
		From    string `json:"from,omitempty" jsonschema:"first day, YYYY-MM-DD"`
		To      string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD"`
		Sport   string `json:"sport,omitempty" jsonschema:"sport or sub-sport of the watch or a Garmin Connect activity type, e.g. running, yoga, indoor_cardio"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many of the newest to return (default 30); total counts all that match"`
		Connect bool   `json:"connect,omitempty" jsonschema:"also add activities from Garmin Connect (sign-in required)"`
	}
	compareIn struct {
		Files []string `json:"files" jsonschema:"2 to 5 activity files from activity_history (connect:ID for Connect activities)"`
	}
	similarIn struct {
		File    string `json:"file" jsonschema:"activity file from activity_history"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many to return (default 10)"`
		Connect bool   `json:"connect,omitempty" jsonschema:"also search Garmin Connect (sign-in required)"`
	}
	volumeIn struct {
		Period  string `json:"period,omitempty" jsonschema:"week (default, ISO weeks from Monday), month or range"`
		From    string `json:"from,omitempty" jsonschema:"first day of a range, YYYY-MM-DD"`
		To      string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD; default today"`
		Count   int    `json:"count,omitempty" jsonschema:"how many weeks or months (default 4)"`
		Connect bool   `json:"connect,omitempty" jsonschema:"also count activities from Garmin Connect (sign-in required)"`
	}
	loadIn struct {
		Days        int     `json:"days,omitempty" jsonschema:"days to return, ending today (default 42)"`
		RestHR      float64 `json:"restHr,omitempty" jsonschema:"resting heart rate; default the last 7 days from Garmin Connect"`
		MaxHR       float64 `json:"maxHr,omitempty" jsonschema:"maximum heart rate; default the highest recorded in an activity"`
		ThresholdHR float64 `json:"thresholdHr,omitempty" jsonschema:"lactate threshold heart rate; default 90 % of maxHr"`
		Connect     bool    `json:"connect,omitempty" jsonschema:"also use activities from Garmin Connect"`
	}
	effortIn struct {
		File string `json:"file" jsonschema:"activity file on the watch, from activity_history"`
	}
	strengthIn struct {
		Exercise string `json:"exercise,omitempty" jsonschema:"part of an exercise name, e.g. BENCH_PRESS or SQUAT"`
		Connect  bool   `json:"connect,omitempty" jsonschema:"also read sets from Garmin Connect, which keeps edited sets"`
	}
)

func (t *Tools) registerAnalysis(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_history",
		Description: "Every activity garminctl has seen: files on the watch, summaries kept on this computer (source journal), and with connect=true Garmin Connect's list. Newest first. The history the other analysis tools use. Without the watch they all use the kept summaries and Garmin Connect; basedOn says so.",
		Annotations: mcpx.ReadOnly("Activity history", mcpx.Online),
	}, func(ctx context.Context, in historyIn) (*activities.ActivityHistory, error) {
		from, to, err := activities.DayRange(in.From, in.To)
		if err != nil {
			return nil, err
		}

		if in.Limit <= 0 {
			in.Limit = defaultActivities
		}

		return t.Actions.ActivityHistory.Run(ctx, activities.HistoryQuery{Sport: in.Sport, From: from, To: to, Limit: in.Limit, Connect: in.Connect})
	})
	srv.Narrow("activity_history", "Pass a smaller limit, a sport or a from/to day range.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_compare",
		Description: "Compare 2 to 5 activities: time, distance, pace, heart rate and ascent, with the spread of each (similar under 10 %, moderate under 25 %, large above).",
		Annotations: mcpx.ReadOnly("Compare activities", mcpx.Online),
	}, func(ctx context.Context, in compareIn) (*activities.Comparison, error) {
		return t.Actions.CompareActivities.Run(ctx, in.Files)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_similar",
		Description: "Find activities like one: same sport, distance and duration within 20 %, ascent within 30 %, scored 0 to 1.",
		Annotations: mcpx.ReadOnly("Similar activities", mcpx.Online),
	}, func(ctx context.Context, in similarIn) (*activities.SimilarReport, error) {
		return t.Actions.SimilarActivities.Run(ctx, in.File, in.Limit, in.Connect)
	})

	t.registerTraining(srv)
}

func (t *Tools) registerTraining(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_volume",
		Description: "Training volume per ISO week, calendar month or date range: count, time, distance, ascent and calories, in total and per sport, with the change from the period before.",
		Annotations: mcpx.ReadOnly("Training volume", mcpx.Online),
	}, func(ctx context.Context, in volumeIn) (*activities.VolumeReport, error) {
		from, to, err := activities.DayRange(in.From, in.To)
		if err != nil {
			return nil, err
		}

		return t.Actions.TrainingVolume.Run(ctx, in.Period, from, to, in.Count, in.Connect)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_load",
		Description: "Fitness (42-day load), fatigue (7-day load) and form (fitness minus fatigue) per day from heart-rate training stress (hrTSS). This is garminctl's estimate, on a different scale from Garmin's own load.",
		Annotations: mcpx.ReadOnly("Training load", mcpx.Online),
	}, func(ctx context.Context, in loadIn) (*activities.LoadModel, error) {
		return t.Actions.TrainingLoad.Run(ctx, activities.LoadInputs{RestHR: in.RestHR, MaxHR: in.MaxHR, ThresholdHR: in.ThresholdHR}, in.Days, in.Connect)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_effort",
		Description: "Cardiac drift (speed per heartbeat, first half against second, for efforts of 60 minutes or more) and climbs (3 % or steeper, at least 50 m gain) of one activity on the watch, from every record.",
		Annotations: mcpx.ReadOnly("Effort analysis"),
	}, func(ctx context.Context, in effortIn) (*activities.Effort, error) {
		return t.Actions.Effort.Run(ctx, in.File)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "strength_progress",
		Description: "Strength history per exercise from the sets the watch recorded (and Connect's edited sets with connect=true or without the watch): sets, reps, top and working weight, estimated one-rep max (Epley) and the next working weight to try.",
		Annotations: mcpx.ReadOnly("Strength progress", mcpx.Online),
	}, func(ctx context.Context, in strengthIn) (*activities.StrengthReport, error) {
		return t.Actions.Strength.Run(ctx, in.Exercise, in.Connect)
	})
}
