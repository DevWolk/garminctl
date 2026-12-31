package mcp

import (
	"cmp"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

// RegisterPrompts adds the guided questions about health.
func (t *Tools) RegisterPrompts(srv *mcpx.Server) {
	srv.AddPrompt(&mcp.Prompt{
		Name: "readiness_check", Title: "Readiness check",
		Description: "Decide how hard to train today from sleep, HRV, body battery and recent load.",
	}, func(map[string]string) string {
		return `Should I train hard today?
1. Call health_daily for 7 days and health_extras for HRV; compare last night's sleep, resting heart rate, stress and body battery with the week.
2. Call training_load for 14 days and read today's form.
3. Answer with one of: hard, moderate, easy or rest, and the two or three reasons that decided it.`
	}, "health_daily", "health_extras", "training_load")

	srv.AddPrompt(&mcp.Prompt{
		Name: "health_summary", Title: "Health summary",
		Description: "Summarise health trends: sleep, resting heart rate, stress, body battery and weight.",
		Arguments:   []*mcp.PromptArgument{{Name: "days", Description: "days to cover, default 30"}},
	}, func(a map[string]string) string {
		return "Summarise my health over the last " + cmp.Or(a["days"], "30") + ` days.
1. Call health_history for those days and health_extras with parts fitness and weight.
2. Describe the trend of sleep, resting heart rate, stress, body battery and weight, and the days that stand out.
3. Keep it short and say which values Garmin Connect did not provide.`
	}, "health_history", "health_extras")
}
