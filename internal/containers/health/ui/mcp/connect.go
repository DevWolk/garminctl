package mcp

import (
	"context"
	"time"

	"github.com/DevWolk/garminctl/internal/containers/health"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	connectListIn struct {
		Start  int    `json:"start,omitempty" jsonschema:"how many of the newest matching activities to skip"`
		Limit  int    `json:"limit,omitempty" jsonschema:"how many activities to return (default 20, at most 100)"`
		From   string `json:"from,omitempty" jsonschema:"first day, YYYY-MM-DD"`
		To     string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD"`
		Type   string `json:"type,omitempty" jsonschema:"Connect activity type key, e.g. running, strength_training, yoga"`
		Search string `json:"search,omitempty" jsonschema:"words in the activity name"`
	}
	connectListResult struct {
		Activities []health.ConnectActivity `json:"activities"`
	}
	connectIDIn struct {
		ID int64 `json:"id" jsonschema:"activity id from connect_activities"`
	}
	connectUpdateIn struct {
		ID int64 `json:"id" jsonschema:"activity id from connect_activities"`
		health.ActivityChange
	}
	connectSetsIn struct {
		ID   int64            `json:"id" jsonschema:"strength activity id from connect_activities"`
		Sets []health.SetSpec `json:"sets" jsonschema:"every set in order; replaces the activity's sets"`
	}
	connectDeleteIn struct {
		ID      int64 `json:"id" jsonschema:"activity id from connect_activities"`
		Confirm bool  `json:"confirm,omitempty" jsonschema:"true deletes the activity from Garmin Connect; without it the tool only names it"`
	}
	connectDeleteResult struct {
		Deleted     *health.ConnectActivity `json:"deleted,omitempty"`
		WouldDelete *health.ConnectActivity `json:"wouldDelete,omitempty"`
		Note        string                  `json:"note"`
	}
	importIn struct {
		Name string `json:"name" jsonschema:"file name ending in .fit, .gpx or .tcx"`
		Data string `json:"data" jsonschema:"the file's bytes, standard base64"`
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
	gearResult struct {
		Gear []health.Gear `json:"gear"`
	}
	gearLinkIn struct {
		Gear     string `json:"gear" jsonschema:"gear id from gear_list"`
		Activity int64  `json:"activity" jsonschema:"activity id from connect_activities"`
		Unlink   bool   `json:"unlink,omitempty" jsonschema:"true removes the gear from the activity"`
	}
	gearLinkResult struct {
		OK       bool   `json:"ok"`
		Gear     string `json:"gear"`
		Activity int64  `json:"activity"`
		Linked   bool   `json:"linked"`
	}
)

// registerConnect adds the tools for activities and data kept in Garmin Connect.
func (t *Tools) registerConnect(srv *mcpx.Server) {
	t.registerConnectActivities(srv)
	t.registerConnectWrites(srv)
	t.registerConnectAccount(srv)
}

func (t *Tools) registerConnectActivities(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activities",
		Description: "List activities stored in Garmin Connect, newest first, including ones the watch has already deleted. Filter by day range, type key or words in the name. Use id with connect_activity. Sign-in required.",
		Annotations: mcpx.ReadOnly("Connect activities", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in connectListIn) (connectListResult, error) {
		list, err := (health.ConnectActivitiesAction{Access: t.AccessFor(lease.Session())}).Run(ctx, health.ConnectQuery(in))

		return connectListResult{Activities: list}, err
	}))
	srv.Narrow("connect_activities", "Pass a smaller limit or a from/to day range.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity",
		Description: "One Garmin Connect activity: training effect, load, perceived effort (1-10) and feel, laps, heart rate zones, weather and strength sets (weight in kg). Sign-in required.",
		Annotations: mcpx.ReadOnly("Connect activity", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in connectIDIn) (*health.ConnectActivityDetail, error) {
		return (health.ConnectActivityAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.ID)
	}))
}

func (t *Tools) registerConnectWrites(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_update",
		Description: "Change a Garmin Connect activity's name, description, type key, perceived effort (rpe 1-10) or feel (normal, weak, very weak, strong or very strong). Only the given fields change.",
		Annotations: mcpx.Writes("Edit activity", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in connectUpdateIn) (*health.ConnectActivityDetail, error) {
		return (health.UpdateActivityAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.ID, in.ActivityChange)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_sets",
		Description: "Replace the strength sets of a Garmin Connect activity: exercise (category and name from workout_exercises), reps, weight in kg and rest sets. Pass every set; sets left out are removed.",
		Annotations: mcpx.Writes("Edit strength sets", true, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in connectSetsIn) (*health.ConnectActivityDetail, error) {
		return (health.SetExercisesAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.ID, in.Sets)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_delete",
		Description: "Delete an activity from Garmin Connect. Without confirm it only names the activity; with confirm=true it is deleted and cannot be restored. The file on the watch is not touched.",
		Annotations: mcpx.Writes("Delete activity", true, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in connectDeleteIn) (connectDeleteResult, error) {
		a := health.DeleteActivityAction{Access: t.AccessFor(lease.Session())}

		if !in.Confirm {
			act, err := a.Preview(ctx, in.ID)
			if err != nil {
				return connectDeleteResult{}, err
			}

			return connectDeleteResult{WouldDelete: act, Note: "Nothing was deleted. Ask the user, then call again with confirm=true."}, nil
		}

		act, err := a.Run(ctx, in.ID)
		if err != nil {
			return connectDeleteResult{}, err
		}

		return connectDeleteResult{Deleted: act, Note: "Deleted from Garmin Connect."}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_import",
		Description: "Import a FIT, GPX or TCX activity that did not come from the watch into Garmin Connect. duplicate=true means Connect already has it.",
		Annotations: mcpx.Writes("Import activity", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in importIn) (*health.Imported, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return (health.ImportAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Name, data)
	}))
}

func (t *Tools) registerConnectAccount(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_log_hydration",
		Description: "Add water (ml) to a day's intake in Garmin Connect; a negative amount takes it away. Returns the day's new total.",
		Annotations: mcpx.Writes("Log water", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in hydrationIn) (*health.Hydration, error) {
		return (health.LogHydrationAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.ML, in.Date, time.Time{})
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_delete_weight",
		Description: "Delete a weight entry from Garmin Connect, such as one health_log_weight added by mistake. Without confirm it lists the day's entries; with confirm=true it deletes the one named by id.",
		Annotations: mcpx.Writes("Delete weight entry", true, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in weightDeleteIn) (weightDeleteResult, error) {
		a := health.DeleteWeighInAction{Access: t.AccessFor(lease.Session())}

		if !in.Confirm {
			w, list, err := a.Preview(ctx, in.Date, in.ID)
			if err != nil && list == nil {
				return weightDeleteResult{}, err
			}

			note := "Nothing was deleted. Ask the user, then call again with confirm=true."
			if err != nil {
				note = "Nothing was deleted. " + err.Error() + "."
			}

			return weightDeleteResult{WouldDelete: w, Entries: list, Note: note}, nil
		}

		w, err := a.Run(ctx, in.Date, in.ID)
		if err != nil {
			return weightDeleteResult{}, err
		}

		return weightDeleteResult{Deleted: w, Note: "Deleted from Garmin Connect."}, nil
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_goals",
		Description: "List Garmin Connect goals that are active, future or past, with Connect's own fields. Sign-in required.",
		Annotations: mcpx.ReadOnly("Goals", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in goalsIn) (goalsResult, error) {
		goals, err := (health.GoalsAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Status)

		return goalsResult{Goals: goals}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "health_challenges",
		Description: "List Garmin Connect badge challenges (in progress, available, completed), past ad hoc challenges and virtual challenges in progress. Sign-in required.",
		Annotations: mcpx.ReadOnly("Challenges", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (*health.Challenges, error) {
		return (health.ChallengesAction{Access: t.AccessFor(lease.Session())}).Run(ctx)
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "gear_list",
		Description: "List gear in Garmin Connect, such as shoes, with total distance, activity count and the distance at which to retire it. Sign-in required.",
		Annotations: mcpx.ReadOnly("Gear", true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, _ empty) (gearResult, error) {
		gear, err := (health.GearAction{Access: t.AccessFor(lease.Session())}).Run(ctx)

		return gearResult{Gear: gear}, err
	}))

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "gear_link",
		Description: "Add gear to a Garmin Connect activity so its distance counts toward the gear, or remove it with unlink=true.",
		Annotations: mcpx.Writes("Link gear", false, true),
	}, mcpx.WithWatch(t.Manager, t.BindContext, func(ctx context.Context, lease *watchsession.Lease, in gearLinkIn) (gearLinkResult, error) {
		if err := (health.LinkGearAction{Access: t.AccessFor(lease.Session())}).Run(ctx, in.Gear, in.Activity, in.Unlink); err != nil {
			return gearLinkResult{}, err
		}

		return gearLinkResult{OK: true, Gear: in.Gear, Activity: in.Activity, Linked: !in.Unlink}, nil
	}))
}
