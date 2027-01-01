// Package mcp offers the activities actions as tools.
package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// defaultActivities is how many activities a list returns when nobody says.
const defaultActivities = 30

// Tools has the actions of the feature.
type Tools struct {
	Actions activities.Actions
}

type (
	empty  struct{}
	listIn struct {
		Limit int    `json:"limit,omitempty" jsonschema:"how many of the newest matching activities to return (default 30)"`
		From  string `json:"from,omitempty" jsonschema:"first day to include, YYYY-MM-DD in the computer's time zone"`
		To    string `json:"to,omitempty" jsonschema:"last day to include, YYYY-MM-DD in the computer's time zone"`
	}
)

type detailIn struct {
	File   string `json:"file" jsonschema:"activity file name from activities_list"`
	Points int    `json:"points,omitempty" jsonschema:"also return at most this many points of the track, e.g. 200"`
}

// RegisterTools adds the activity, gear and training tools.
func (t *Tools) RegisterTools(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "activities_list",
		Description: "List recorded activities, newest first, with time, sport, distance, calories and heart rate. from and to limit the days; total counts every match, also beyond limit. Call again while pending > 0. Use file with activity_detail.",
		Annotations: mcpx.ReadOnly("List activities", false),
	}, t.activities)
	srv.Narrow("activities_list", "Pass a smaller limit or a from/to day range.")
	srv.Narrow("activity_detail", "Pass fewer points.")

	mcpx.AddWatchTool(srv, &mcp.Tool{
		Name:        "activity_detail",
		Description: "One activity with its laps and strength sets; points adds the track (seconds, lat/lon, heart rate, speed, altitude).",
		Annotations: mcpx.ReadOnly("Activity detail", false),
	}, func(ctx context.Context, sess *watchsession.Session, in detailIn) (*activities.ActivityDetail, error) {
		return t.Actions.ReadActivity.Run(ctx, sess, in.File, in.Points)
	})

	t.registerExport(srv)
	t.registerConnect(srv)
	t.registerAnalysis(srv)
}

func (t *Tools) activities(ctx context.Context, in listIn) (*activities.ActivityList, error) {
	from, to, err := activities.DayRange(in.From, in.To)
	if err != nil {
		return nil, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = defaultActivities
	}

	return t.Actions.ListActivities.Run(ctx, activities.ListQuery{From: from, To: to, Limit: limit})
}

// ToolProfile names these tools for the -tools option.
func (t *Tools) ToolProfile() string { return "activities" }
