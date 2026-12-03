package mcp

import (
	"context"
	"errors"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	historyIn struct {
		From    string `json:"from,omitempty" jsonschema:"first day, YYYY-MM-DD"`
		To      string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD"`
		Sport   string `json:"sport,omitempty" jsonschema:"sport or sub-sport, e.g. running, walking, training"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many of the newest to return (default all)"`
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

// withLease runs fn with a watch lease, as WithWatch does for a whole tool.
func (t *Tools) withLease(ctx context.Context, fn func(context.Context, *watchsession.Lease) error) error {
	lease, err := t.Manager.Acquire(ctx)
	if err != nil {
		return err
	}

	err = fn(lease.Context(), lease)
	if errors.Is(err, device.ErrDisconnected) {
		err = errors.Join(err, t.Manager.DropAt(lease.Epoch()))
	}

	return errors.Join(err, lease.Release())
}

// analyst gives the shared analysis the tools' watch lease.
func (t *Tools) analyst() health.Analyst {
	return health.Analyst{
		Activities: t.Activities,
		Profile:    t.Profile,
		AccessFor:  t.AccessFor,
		Lease: func(ctx context.Context, fn func(context.Context, *watchsession.Session) error) error {
			return t.withLease(ctx, func(ctx context.Context, lease *watchsession.Lease) error {
				return fn(ctx, lease.Session())
			})
		},
	}
}

func (t *Tools) bind(ctx context.Context) (context.Context, context.CancelFunc) {
	if t.BindContext != nil {
		return t.BindContext(ctx)
	}

	return ctx, func() {}
}

func handler[In, Out any](t *Tools, body func(context.Context, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		ctx, cancel := t.bind(ctx)
		defer cancel()

		out, err := body(ctx, in)

		return nil, out, err
	}
}

func (t *Tools) registerAnalysis(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_history",
		Description: "Every activity garminctl has seen: files on the watch, summaries kept after the watch deleted a file (source journal), and with connect=true Garmin Connect's list. Newest first. The history the other analysis tools use.",
		Annotations: mcpx.ReadOnly("Activity history", true),
	}, handler(t, func(ctx context.Context, in historyIn) (*health.ActivityHistory, error) {
		from, to, err := health.DayRange(in.From, in.To)
		if err != nil {
			return nil, err
		}

		h, err := t.analyst().History(ctx, in.Connect, from)
		if err != nil {
			return nil, err
		}

		h.Filter(in.Sport, from, to, in.Limit)

		return h, nil
	}))
	srv.Narrow("activity_history", "Pass a smaller limit, a sport or a from/to day range.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_compare",
		Description: "Compare 2 to 5 activities: time, distance, pace, heart rate and ascent, with the spread of each (similar under 10 %, moderate under 25 %, large above).",
		Annotations: mcpx.ReadOnly("Compare activities", true),
	}, handler(t, func(ctx context.Context, in compareIn) (*health.Comparison, error) {
		return t.analyst().CompareFiles(ctx, in.Files)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_similar",
		Description: "Find activities like one: same sport, distance and duration within 20 %, ascent within 30 %, scored 0 to 1.",
		Annotations: mcpx.ReadOnly("Similar activities", true),
	}, handler(t, func(ctx context.Context, in similarIn) (*health.SimilarReport, error) {
		return t.analyst().SimilarTo(ctx, in.File, in.Limit, in.Connect)
	}))

	t.registerTraining(srv)
	t.registerPrompts(srv)
}

func (t *Tools) registerTraining(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_volume",
		Description: "Training volume per ISO week, calendar month or date range: count, time, distance, ascent and calories, in total and per sport, with the change from the period before.",
		Annotations: mcpx.ReadOnly("Training volume", true),
	}, handler(t, func(ctx context.Context, in volumeIn) (*health.VolumeReport, error) {
		from, to, err := health.DayRange(in.From, in.To)
		if err != nil {
			return nil, err
		}

		return t.analyst().TrainingVolume(ctx, in.Period, from, to, in.Count, in.Connect)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "training_load",
		Description: "Fitness (42-day load), fatigue (7-day load) and form (fitness minus fatigue) per day from heart-rate training stress (hrTSS). This is garminctl's estimate, on a different scale from Garmin's own load.",
		Annotations: mcpx.ReadOnly("Training load", true),
	}, handler(t, func(ctx context.Context, in loadIn) (*health.LoadModel, error) {
		return t.analyst().TrainingLoad(ctx, health.LoadInputs{RestHR: in.RestHR, MaxHR: in.MaxHR, ThresholdHR: in.ThresholdHR}, in.Days, in.Connect)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activity_effort",
		Description: "Cardiac drift (speed per heartbeat, first half against second, for efforts of 60 minutes or more) and climbs (3 % or steeper, at least 50 m gain) of one activity on the watch, from every record.",
		Annotations: mcpx.ReadOnly("Effort analysis", false),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in effortIn) (*health.Effort, error) {
		return (health.EffortAction{Profile: t.Profile}).Run(ctx, lease.Session(), in.File)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "strength_progress",
		Description: "Strength history per exercise from the sets the watch recorded (and Connect's edited sets with connect=true): sets, reps, top and working weight, estimated one-rep max (Epley) and the next working weight to try.",
		Annotations: mcpx.ReadOnly("Strength progress", true),
	}, handler(t, func(ctx context.Context, in strengthIn) (*health.StrengthReport, error) {
		return t.analyst().Strength(ctx, in.Exercise, in.Connect)
	}))
}

func (t *Tools) registerPrompts(srv *mcpx.Server) {
	prompts := []struct {
		name, title, description string
		arg                      *mcp.PromptArgument
		text                     func(map[string]string) string
		tools                    []string
	}{
		{
			name: "training_review", title: "Training review",
			description: "Review the last weeks of training: volume, load and what to change.",
			arg:         &mcp.PromptArgument{Name: "weeks", Description: "how many weeks to review, default 4"},
			text: func(a map[string]string) string {
				return "Review my training of the last " + or(a["weeks"], "4") + ` weeks.
1. Call training_volume with period=week and that count; note the change from week to week per sport.
2. Call training_load and describe fitness, fatigue and form now and their trend. Say that it is garminctl's hrTSS estimate.
3. Name what went well, what is missing (for example strength, long efforts or rest days) and suggest the next week in a few lines.`
			},
			tools: []string{"training_volume", "training_load"},
		},
		{
			name: "readiness_check", title: "Readiness check",
			description: "Decide how hard to train today from sleep, HRV, body battery and recent load.",
			text: func(map[string]string) string {
				return `Should I train hard today?
1. Call health_daily for 7 days and health_extras for HRV; compare last night's sleep, resting heart rate, stress and body battery with the week.
2. Call training_load for 14 days and read today's form.
3. Answer with one of: hard, moderate, easy or rest, and the two or three reasons that decided it.`
			},
			tools: []string{"health_daily", "health_extras", "training_load"},
		},
		{
			name: "activity_deep_dive", title: "Activity deep dive",
			description: "Look at one activity in depth: laps, heart rate, drift, climbs and similar sessions.",
			arg:         &mcp.PromptArgument{Name: "file", Description: "activity file; default the newest"},
			text: func(a map[string]string) string {
				return "Analyse the activity " + or(a["file"], "I did last (find it with activity_history)") + `.
1. Call activity_detail with points=-1 for laps, then activity_effort for cardiac drift and climbs.
2. Call activity_similar and compare it with the closest earlier ones using activity_compare.
3. Summarise pacing, heart rate, drift and climbs, and how it compares with the similar sessions.`
			},
			tools: []string{"activity_history", "activity_detail", "activity_effort", "activity_similar", "activity_compare"},
		},
		{
			name: "compare_recent", title: "Compare recent activities",
			description: "Compare the latest activities of one sport.",
			arg:         &mcp.PromptArgument{Name: "sport", Description: "sport, e.g. running or walking"},
			text: func(a map[string]string) string {
				return "Compare my latest " + or(a["sport"], "") + ` activities.
1. Call activity_history with that sport and limit=5.
2. Call activity_compare with their files.
3. Say which metrics changed most and whether that points to better fitness, fatigue or just different routes.`
			},
			tools: []string{"activity_history", "activity_compare"},
		},
		{
			name: "health_summary", title: "Health summary",
			description: "Summarise health trends: sleep, resting heart rate, stress, body battery and weight.",
			arg:         &mcp.PromptArgument{Name: "days", Description: "days to cover, default 30"},
			text: func(a map[string]string) string {
				return "Summarise my health over the last " + or(a["days"], "30") + ` days.
1. Call health_history for those days and health_extras.
2. Describe the trend of sleep, resting heart rate, stress, body battery and weight, and the days that stand out.
3. Keep it short and say which values Garmin Connect did not provide.`
			},
			tools: []string{"health_history", "health_extras"},
		},
	}

	for _, p := range prompts {
		prompt := &mcp.Prompt{Name: p.name, Title: p.title, Description: p.description}
		if p.arg != nil {
			prompt.Arguments = []*mcp.PromptArgument{p.arg}
		}

		srv.AddPrompt(prompt, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return &mcp.GetPromptResult{
				Description: p.title,
				Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: p.text(req.Params.Arguments)}}},
			}, nil
		}, p.tools...)
	}
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}

	return v
}
