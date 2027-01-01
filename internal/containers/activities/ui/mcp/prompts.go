package mcp

import (
	"cmp"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

// RegisterPrompts adds the guided questions about training.
func (t *Tools) RegisterPrompts(srv *mcpx.Server) {
	srv.AddPrompt(&mcp.Prompt{
		Name: "training_review", Title: "Training review",
		Description: "Review the last weeks of training: volume, load and what to change.",
		Arguments:   []*mcp.PromptArgument{{Name: "weeks", Description: "how many weeks to review, default 4"}},
	}, func(a map[string]string) string {
		return "Review my training of the last " + cmp.Or(a["weeks"], "4") + ` weeks.
1. Call training_volume with period=week and that count; note the change from week to week per sport.
2. Call training_load and describe fitness, fatigue and form now and their trend. Say that it is garminctl's hrTSS estimate.
3. Name what went well, what is missing (for example strength, long efforts or rest days) and suggest the next week in a few lines.`
	}, "training_volume", "training_load")

	srv.AddPrompt(&mcp.Prompt{
		Name: "activity_deep_dive", Title: "Activity deep dive",
		Description: "Look at one activity in depth: laps, heart rate, drift, climbs and similar sessions.",
		Arguments:   []*mcp.PromptArgument{{Name: "file", Description: "activity file; default the newest"}},
	}, func(a map[string]string) string {
		return "Analyse the activity " + cmp.Or(a["file"], "I did last (find it with activity_history)") + `.
1. Call activity_detail for laps, then activity_effort for cardiac drift and climbs.
2. Call activity_similar and compare it with the closest earlier ones using activity_compare.
3. Summarise pacing, heart rate, drift and climbs, and how it compares with the similar sessions.`
	}, "activity_history", "activity_detail", "activity_effort", "activity_similar", "activity_compare")

	srv.AddPrompt(&mcp.Prompt{
		Name: "compare_recent", Title: "Compare recent activities",
		Description: "Compare the latest activities of one sport.",
		Arguments:   []*mcp.PromptArgument{{Name: "sport", Description: "sport, e.g. running or walking"}},
	}, func(a map[string]string) string {
		return "Compare my latest " + a["sport"] + ` activities.
1. Call activity_history with that sport and limit=5.
2. Call activity_compare with their files.
3. Say which metrics changed most and whether that points to better fitness, fatigue or just different routes.`
	}, "activity_history", "activity_compare")
}
