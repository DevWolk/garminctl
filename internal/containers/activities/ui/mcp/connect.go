package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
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
		Activities []activities.ConnectActivity `json:"activities"`
	}
	connectIDIn struct {
		ID int64 `json:"id" jsonschema:"activity id from connect_activities"`
	}
	connectUpdateIn struct {
		ID int64 `json:"id" jsonschema:"activity id from connect_activities"`
		activities.ActivityChange
	}
	connectSetsIn struct {
		ID   int64                `json:"id" jsonschema:"strength activity id from connect_activities"`
		Sets []activities.SetSpec `json:"sets" jsonschema:"every set in order; replaces the activity's sets"`
	}
	connectDeleteIn struct {
		ID      int64 `json:"id" jsonschema:"activity id from connect_activities"`
		Confirm bool  `json:"confirm,omitempty" jsonschema:"true deletes the activity from Garmin Connect; without it the tool only names it"`
	}
	connectDeleteResult struct {
		Deleted     *activities.ConnectActivity `json:"deleted,omitempty"`
		WouldDelete *activities.ConnectActivity `json:"wouldDelete,omitempty"`
		Note        string                      `json:"note"`
	}
	importIn struct {
		Name string `json:"name" jsonschema:"file name ending in .fit, .gpx or .tcx"`
		Data string `json:"data" jsonschema:"the file's bytes, standard base64"`
	}
	gearResult struct {
		Gear []activities.Gear `json:"gear"`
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

// registerConnect adds the tools for activities and gear kept in Garmin Connect.
func (t *Tools) registerConnect(srv *mcpx.Server) {
	t.registerConnectActivities(srv)
	t.registerConnectWrites(srv)
	t.registerGear(srv)
}

func (t *Tools) registerConnectActivities(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activities",
		Description: "List activities stored in Garmin Connect, newest first, including ones the watch has already deleted. Filter by day range, type key or words in the name. Use id with connect_activity. Sign-in required.",
		Annotations: mcpx.ReadOnly("Connect activities", mcpx.Online),
	}, func(ctx context.Context, in connectListIn) (connectListResult, error) {
		list, err := t.Actions.ConnectActivities.Run(ctx, activities.ConnectQuery(in))

		return connectListResult{Activities: list}, err
	})
	srv.Narrow("connect_activities", "Pass a smaller limit or a from/to day range.")

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity",
		Description: "One Garmin Connect activity: training effect, load, perceived effort (1-10) and feel, laps, heart rate zones, weather (°C, km/h), strength sets (weight in kg) and gear (its id is for gear_link). Sign-in required.",
		Annotations: mcpx.ReadOnly("Connect activity", mcpx.Online),
	}, func(ctx context.Context, in connectIDIn) (*activities.ConnectActivityDetail, error) {
		return t.Actions.ConnectActivity.Run(ctx, in.ID)
	})
}

func (t *Tools) registerConnectWrites(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_update",
		Description: "Change a Garmin Connect activity's name, description, type key, perceived effort (rpe 1-10) or feel (normal, weak, very weak, strong or very strong). Only the given fields change.",
		Annotations: mcpx.Writes("Edit activity", mcpx.Online),
	}, func(ctx context.Context, in connectUpdateIn) (*activities.ConnectActivityDetail, error) {
		return t.Actions.UpdateActivity.Run(ctx, in.ID, in.ActivityChange)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_sets",
		Description: "Replace the strength sets of a Garmin Connect activity: exercise (category and name from workout_exercises), reps, weight in kg and rest sets. Pass every set; sets left out are removed.",
		Annotations: mcpx.Writes("Edit strength sets", mcpx.Destructive, mcpx.Online),
	}, func(ctx context.Context, in connectSetsIn) (*activities.ConnectActivityDetail, error) {
		return t.Actions.SetExercises.Run(ctx, in.ID, in.Sets)
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_activity_delete",
		Description: "Delete an activity from Garmin Connect. Without confirm it only names the activity; with confirm=true it is deleted and cannot be restored. The file on the watch is not touched.",
		Annotations: mcpx.Writes("Delete activity", mcpx.Destructive, mcpx.Online),
	}, func(ctx context.Context, in connectDeleteIn) (connectDeleteResult, error) {
		if !in.Confirm {
			act, err := t.Actions.DeleteActivity.Preview(ctx, in.ID)
			if err != nil {
				return connectDeleteResult{}, err
			}

			return connectDeleteResult{WouldDelete: act, Note: mcpx.NothingDeleted}, nil
		}

		act, err := t.Actions.DeleteActivity.Run(ctx, in.ID)
		if err != nil {
			return connectDeleteResult{}, err
		}

		return connectDeleteResult{Deleted: act, Note: "Deleted from Garmin Connect."}, nil
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "connect_import",
		Description: "Import a FIT, GPX or TCX activity that did not come from the watch into Garmin Connect. duplicate=true means Connect already has it.",
		Annotations: mcpx.Writes("Import activity", mcpx.Online),
	}, func(ctx context.Context, in importIn) (*activities.Imported, error) {
		data, err := mcpx.DecodeFile(in.Data)
		if err != nil {
			return nil, err
		}

		return t.Actions.Import.Run(ctx, in.Name, data)
	})
}

func (t *Tools) registerGear(srv *mcpx.Server) {
	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "gear_list",
		Description: "List gear in Garmin Connect, such as shoes, with total distance, activity count and the distance at which to retire it. Sign-in required.",
		Annotations: mcpx.ReadOnly("Gear", mcpx.Online),
	}, func(ctx context.Context, _ empty) (gearResult, error) {
		gear, err := t.Actions.Gear.Run(ctx)

		return gearResult{Gear: gear}, err
	})

	mcpx.AddTool(srv, &mcp.Tool{
		Name:        "gear_link",
		Description: "Add gear to a Garmin Connect activity so its distance counts toward the gear, or remove it with unlink=true.",
		Annotations: mcpx.Writes("Link gear", mcpx.Online),
	}, func(ctx context.Context, in gearLinkIn) (gearLinkResult, error) {
		if err := t.Actions.LinkGear.Run(ctx, in.Gear, in.Activity, in.Unlink); err != nil {
			return gearLinkResult{}, err
		}

		return gearLinkResult{OK: true, Gear: in.Gear, Activity: in.Activity, Linked: !in.Unlink}, nil
	})
}
