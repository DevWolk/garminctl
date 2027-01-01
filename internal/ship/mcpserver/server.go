// Package mcpserver exposes watch and Garmin Connect tools over MCP.
package mcpserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Runtime is the process that a server runs in: its lifetime, its watch and its
// joined shutdown.
type Runtime interface {
	Context() context.Context
	Manager() *watchsession.Manager
	Close(context.Context) error
}

// instruction is one sentence group of the server instructions; it is sent
// only when every tool in tools is on and, when anyOf is set, one of anyOf.
type instruction struct {
	text  string
	tools []string
	anyOf []string
}

var instructions = []instruction{
	{text: "Manage a Garmin watch over USB and access Garmin Connect after sign-in."},
	{text: "Health data and goals are kept in Garmin Connect and available without a watch.", tools: []string{"health_daily"}},
	{text: "Gear, the activities in Garmin Connect and the training analysis are available without a watch.", tools: []string{"connect_activities"}},
	{text: "Workouts, their calendar and training plans are kept in Garmin Connect and available without a watch.", tools: []string{"workouts_list"}},
	{text: "Use watch_settings_schema before changing watch settings. Address fields by message and field name (deviceSettings.backlightMode) or number.", tools: []string{"watch_settings_schema"}},
	{text: "watch_set_settings queues changes for the next USB disconnect; check them first with dryRun, and tell the user to unplug the watch.", tools: []string{"watch_set_settings"}},
	{text: "After the user reconnects the watch, check the changes with watch_settings_verify.", tools: []string{"watch_settings_verify"}},
	{text: "watch_settings_snapshot and watch_settings_diff show what a sync, update or change on the watch altered.", tools: []string{"watch_settings_snapshot", "watch_settings_diff"}},
	{text: "App settings use watch_app_settings and watch_set_app_settings, which save directly to the watch.", tools: []string{"watch_app_settings", "watch_set_app_settings"}},
	{text: "watch_set_app_hidden and watch_arrange_apps queue their changes for the unplug: watch_apps lists what waits and watch_cancel_app_changes drops it.", tools: []string{"watch_apps", "watch_arrange_apps"}},
	{text: "Use cloud_set_settings for fields marked managedByConnect so future Connect syncs use the same values.", tools: []string{"cloud_set_settings"}},
	{text: "Sign in through the web UI or \"garminctl cloud login\"; never ask for a password in this conversation."},
	{text: "cloud_sync uploads recorded files and downloads queued settings, apps, workouts and courses.", tools: []string{"cloud_sync"}},
	{text: "watch_install_update verifies downloads and writes them to the watch for installation on unplug. Primary firmware updates restart the watch; ask the user before installing them.", tools: []string{"watch_install_update"}},
	{text: "Tools that delete something only describe what they would delete; call them again with confirm=true after the user agrees.", anyOf: []string{
		"watch_delete_file", "watch_remove_app", "watch_cancel_app_changes", "watch_free_space", "watch_remove_update_file", "music_remove", "navigation_remove",
		"workout_delete", "workout_unschedule", "training_plan_remove", "connect_activity_delete", "health_delete_weight",
	}},
	{text: "Tools that take a file want its content as base64 in data, never a path on the computer.", anyOf: []string{"watch_install_app", "music_add", "navigation_send_gpx", "connect_import"}},
	{text: "watch_backup copies the watch into a new folder it chooses in the garminctl cache and returns that folder.", tools: []string{"watch_backup"}},
	{text: "App installations and updates can arrive through the Connect queue, watch_install_app or a .PRG file uploaded in the web UI.", tools: []string{"watch_install_app"}},
	{text: "Use IDs returned by the tools, never guessed ones:"},
	{text: "- watch_apps names, file ids or store ids for the app tools;", tools: []string{"watch_apps"}},
	{text: "- a software partNumber from watch_check_updates for watch_install_update;", tools: []string{"watch_install_update"}},
	{text: "- activities_list file for activity_detail and activity_export;", tools: []string{"activity_detail"}},
	{text: "- workouts_list id for the workout tools;", tools: []string{"workouts_list"}},
	{text: "- workout_schedule scheduleId, or the id of a workout item in workout_calendar, for workout_reschedule and workout_unschedule;", tools: []string{"workout_schedule"}},
	{text: "- training_plans or training_plan_search trainingPlanId for training_plan_tasks;", tools: []string{"training_plan_tasks"}},
	{text: "- training_plan_search trainingPlanId for training_plan_schedule;", tools: []string{"training_plan_schedule"}},
	{text: "- training_plans trainingPlanId for training_plan_remove, never the one from training_plan_search;", tools: []string{"training_plan_remove"}},
	{text: "- workout_exercises id for a workout step's exercise;", tools: []string{"workout_exercises"}},
	{text: "- music_list paths for music_playlist and music_remove;", tools: []string{"music_playlist", "music_remove"}},
	{text: "- store_search id for store_app.", tools: []string{"store_search"}},
	{text: "A read-only tool refuses a result larger than about 80 KB and says how to ask for less."},
}

// instructionsFor joins the instructions whose tools are all on.
func instructionsFor(s *mcpx.Server) string {
	var parts []string

	for _, in := range instructions {
		if s.Has(in.tools...) && (len(in.anyOf) == 0 || slices.ContainsFunc(in.anyOf, func(t string) bool { return s.Has(t) })) {
			parts = append(parts, in.text)
		}
	}

	return strings.Join(parts, "\n")
}

// ServeRuntime runs the supplied MCP transport with process owners from app wiring.
// It closes the supplied runtime before returning.
func ServeRuntime(runtime Runtime, transport mcp.Transport, version string, policy mcpx.Policy, registrars ...mcpx.ToolRegistrar) (err error) {
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(runtime.Context()), 3*time.Second)
		defer cancel()

		err = errors.Join(err, runtime.Close(closeCtx))
	}()

	srv := newServer(runtime, version, policy, registrars...)

	return srv.Run(runtime.Context(), transport)
}

func newServer(runtime Runtime, version string, policy mcpx.Policy, registrars ...mcpx.ToolRegistrar) *mcp.Server {
	collect := mcpx.NewServer(policy, runtime.Manager())

	for _, registrar := range registrars {
		collect.Mount(registrar)
	}

	return collect.Build(runtime.Context(), &mcp.Implementation{Name: "garminctl", Version: version}, instructionsFor(collect))
}
