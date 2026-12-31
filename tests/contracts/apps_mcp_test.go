package contracts

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	appSettingsTool = "watch_app_settings"
	appArgument     = "app"
	appSchemaTool   = "watch_app_settings_schema"
	contractMissing = "missing"
	cancelAppsTool  = "watch_cancel_app_changes"
	appsTool        = "watch_apps"
	arrangeAppsTool = "watch_arrange_apps"
)

func TestAppsMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	for _, test := range []struct { //nolint:paralleltest // cases share the process schema client and cache environment
		name, tool string
		args       map[string]any
		hash       string
	}{
		{name: "apps list", tool: appsTool, args: map[string]any{}, hash: "ada5f39dd7ec07c9e9f5d1c617ff9e7fdda31de92eacb761c6a018c91fc8d06d"},
		{name: "settings", tool: appSettingsTool, args: map[string]any{appArgument: testdump.AppRef}, hash: "d97e46bbc765ea81be94b5614d655c24fdacf4300a2e435ac8b1c0015c0dad4e"},
		{name: "apps schema", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef}, hash: "1cb8648b5ef0fb4f0da6e49a5e8aa6c51fbc092be2fcaa1234aa741eaf3d47b7"},
		{name: "one key schema", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef, "key": "Mode"}, hash: "777993e2043e3524ee5fed4db9025234b7581ee3e022fd4c986f301a470011c8"},
		{name: "set", tool: "watch_set_app_settings", args: map[string]any{appArgument: testdump.AppRef, "values": map[string]any{"Mode": "Night"}}, hash: "0cafb035a76cb71426bfb35c7c9da6d22e4e1bb1a85b0c281c1c04f7c1c08f78"},
		{name: "missing key", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef, "key": contractMissing}, hash: "9106f803f5da25b6c514ab7bd85680f8428f15b4724b70b533babaf9c136cd38"},
		{name: "missing app", tool: appSettingsTool, args: map[string]any{appArgument: contractMissing}, hash: "191996b780d27504ce14eaab42db8a7c056fb27844a0c238fe8d96d81492d406"},
		{name: "read only", tool: "watch_set_app_settings", args: map[string]any{appArgument: testdump.AppRef, "values": map[string]any{"Locked": 2}}, hash: "963db46f9fcd3640db23d7b67906dc9d5f315a31665d0e63fdf4dced2e4d0afa"},
		{name: "hide missing", tool: "watch_set_app_hidden", args: map[string]any{appArgument: contractMissing, "hidden": true}, hash: "34ff38386cba522b899411c434cba7c4f241605a524a4c44162feaf9fb9f5900"},
		{name: "arrange nothing", tool: arrangeAppsTool, args: map[string]any{"kind": "activity"}, hash: "69afbb79ba1fce909dfe46f0c6c35b2dda7dbda7ddcb4c720d7d3dc95f6de52e"},
		{name: "remove preview", tool: "watch_remove_app", args: map[string]any{appArgument: testdump.AppRef}, hash: "8898b9cce188d9623948017e750da40f844ad2e8d7d28e67aeb41c231e09469f"},
		{name: "remove", tool: "watch_remove_app", args: map[string]any{appArgument: testdump.AppRef, confirmKey: true}, hash: "8258faf1a6a654a748e46782054c4942952c9bbffc08f20da1b910d9155a48a9"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dev, _ := testdump.Apps(t)
			isolateContractAccount(t)
			client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return dev, nil })

			checkMCPResultContract(t, client, test.tool, test.args, test.hash)
		})
	}
}

// queueAnswer holds what the tools of the app queue return.
type queueAnswer struct {
	Apps                       []any
	Pending, Changes           map[string]any
	PendingError, Backup, Note string
	Dropped                    bool
}

// appQueue calls the tools on a watch of its own.
func appQueue(t *testing.T) (device.Device, func(tool string, args map[string]any) queueAnswer) {
	t.Helper()
	testdump.AppEnvironment(t)

	dev, _ := testdump.Apps(t)
	isolateContractAccount(t)
	client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return dev, nil })

	return dev, func(tool string, args map[string]any) (answer queueAnswer) {
		t.Helper()
		callSettingsTool(t, client, tool, args, &answer)

		return answer
	}
}

// An assistant sees what it queued and can take it back.
func TestAppsQueueMCP(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	_, call := appQueue(t)

	if got := call(cancelAppsTool, nil); got.Note != "No change of visibility, order or favourites is waiting." || got.Dropped {
		t.Fatalf("nothing waits: %+v", got)
	}

	for _, change := range []struct {
		tool string
		args map[string]any
	}{
		{arrangeAppsTool, map[string]any{"kind": "glance", "favourite": []string{"Weather"}}},
		{arrangeAppsTool, map[string]any{"kind": "glance", "order": []string{"Stress"}, "before": "Steps", "favourite": []string{"Steps"}, "unfavourite": []string{"Weather"}}},
		{"watch_set_app_hidden", map[string]any{appArgument: "glance:Calendar", "hidden": true}},
	} {
		if got := call(change.tool, change.args); got.Backup == "" || got.Note != "Applied when the USB session ends; ask the user to unplug the watch. watch_apps lists what waits until then." {
			t.Fatalf("%s = %+v", change.tool, got)
		}
	}

	pending := call(appsTool, nil).Pending
	testdump.CheckJSON(t, pending, "9d2e10eeaea86ef6b19af5281a9f639195a8835a4f6c5e2c40893f3ed431bf6c")

	for _, confirm := range []bool{false, true} {
		if got := call(cancelAppsTool, map[string]any{confirmKey: confirm}); got.Dropped != confirm || !reflect.DeepEqual(got.Changes, pending) {
			t.Fatalf("confirm=%t: %+v, want %+v", confirm, got, pending)
		}
	}

	if left := call(appsTool, nil).Pending; !reflect.DeepEqual(left, map[string]any{"entries": []any{}, "order": []any{}}) {
		t.Fatalf("still pending: %+v", left)
	}
}

// A file that broke off while it was written hides neither the apps nor the way out.
func TestABrokenAppQueueCanBeDroppedByAnAssistant(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	const reason = "the app changes that wait in GARMIN/Apps/IN.BIN cannot be read; cancel them first (protobuf: truncated varint)"

	dev, call := appQueue(t)
	if err := dev.Write(t.Context(), apps.PathAppsIn, []byte{0x1a, 0xff}); err != nil {
		t.Fatal(err)
	}

	if got := call(appsTool, nil); got.PendingError != reason || len(got.Apps) == 0 {
		t.Fatalf("apps beside a broken queue: %+v", got)
	}

	if got := call(cancelAppsTool, nil); !strings.HasPrefix(got.Note, reason) || got.Dropped {
		t.Fatalf("without confirm: %+v", got)
	}

	if got := call(cancelAppsTool, map[string]any{confirmKey: true}); !got.Dropped {
		t.Fatalf("with confirm: %+v", got)
	}

	if _, err := dev.Stat(t.Context(), apps.PathAppsIn); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("IN.BIN afterwards: %v", err)
	}
}

func TestAppsMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	client := newMCPContractClient(t)

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		appsTool:                 "c75150d7f5ace016be20b66c4b568c06fa1db52db0f6022c96a8b210ad711cd6",
		appSettingsTool:          "65e5e3e66dfa4d56bc63ecba80fbe4c8a78100fd47d7d669ca4b8382d4cf6e07",
		appSchemaTool:            "7ff45b6a51cd5cc5bf2bceb4d5f0697f8c4e0ab5c69d27290c9ca3f59ce245b8",
		"watch_set_app_settings": "73e411b15f97fcc1e3024d0fff452545029075e0d389dab078ba75771825f079",
		"watch_set_app_hidden":   "1e39f71c6cb3abaf6d4c0daa964a5f3cf4b1b7624d79196ceb9d14612d347581",
		arrangeAppsTool:          "91f15a1675d60061e4f12506f4d4f8f698bd3224db6608e4d2da82d88fccf1bd",
		cancelAppsTool:           "c7799f8bc51fe11f818c89d41acfe1ed77ab7b5299bba86c5733fdcc7a068e16",
		"watch_remove_app":       "9d8ce293062f1b1e33f82c0209bdbe74fa9f8958def69786bcfcd9245c6811a9",
		"watch_install_app":      "673c4587ed83a3708baa6aa4bd70d661da268f0c30ca443ae9b599a786d2a0d1",
	}
	seen := 0

	for _, tool := range tools.Tools {
		if hash, ok := want[tool.Name]; ok {
			seen++

			t.Run(tool.Name, func(t *testing.T) { t.Parallel(); testdump.CheckJSON(t, tool, hash) })
		}
	}

	if seen != len(want) {
		t.Fatalf("registered app tools=%d want=%d", seen, len(want))
	}
}
