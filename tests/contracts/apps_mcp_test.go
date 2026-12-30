package contracts

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	appSettingsTool = "watch_app_settings"
	appArgument     = "app"
	appSchemaTool   = "watch_app_settings_schema"
	contractMissing = "missing"
)

func TestAppsMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	for _, test := range []struct { //nolint:paralleltest // cases share the process schema client and cache environment
		name, tool string
		args       map[string]any
		hash       string
	}{
		{name: "apps list", tool: "watch_apps", args: map[string]any{}, hash: "ad5de76282bd678b58f35c2c959358b03d7f342d84ca07ffc648e8e2607c2a66"},
		{name: "settings", tool: appSettingsTool, args: map[string]any{appArgument: testdump.AppRef}, hash: "64ce521981998d2350f70640cd47c68706d386aa4af103e319ffc51214144f2b"},
		{name: "apps schema", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef}, hash: "1cb8648b5ef0fb4f0da6e49a5e8aa6c51fbc092be2fcaa1234aa741eaf3d47b7"},
		{name: "one key schema", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef, "key": "Mode"}, hash: "cda1dbe81a4704d4e2e8aa4c5a934bf5878af2ef5dd6a25dd4dddacd1d70dd6a"},
		{name: "set", tool: "watch_set_app_settings", args: map[string]any{appArgument: testdump.AppRef, "values": map[string]any{"Mode": "Night"}}, hash: "8b751315e09fb1b4b2988974cf6ef3e6c713b1c1c3a0b52a564b5e873be937d9"},
		{name: "missing key", tool: appSchemaTool, args: map[string]any{appArgument: testdump.AppRef, "key": contractMissing}, hash: "e356cef104f1d80601d9ee5ba30814ccf1e283db9863ddf0191345588f5f2aea"},
		{name: "missing app", tool: appSettingsTool, args: map[string]any{appArgument: contractMissing}, hash: "191996b780d27504ce14eaab42db8a7c056fb27844a0c238fe8d96d81492d406"},
		{name: "read only", tool: "watch_set_app_settings", args: map[string]any{appArgument: testdump.AppRef, "values": map[string]any{"Locked": 2}}, hash: "66fac48d0767c9e6728054c06c94853958ec30eca6b9fdd0a345c3593e1e2535"},
		{name: "hide missing", tool: "watch_set_app_hidden", args: map[string]any{appArgument: contractMissing, "hidden": true}, hash: "34ff38386cba522b899411c434cba7c4f241605a524a4c44162feaf9fb9f5900"},
		{name: "arrange nothing", tool: "watch_arrange_apps", args: map[string]any{"kind": "activity"}, hash: "69afbb79ba1fce909dfe46f0c6c35b2dda7dbda7ddcb4c720d7d3dc95f6de52e"},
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

// TestAppsArrangeMCP compares the reply without its timestamped backup path.
func TestAppsArrangeMCP(t *testing.T) { //nolint:paralleltest // isolates process schema client and cache environment
	testdump.AppEnvironment(t)

	dev, _ := testdump.Apps(t)
	isolateContractAccount(t)
	client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return dev, nil })

	call := func(args map[string]any) map[string]any {
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "watch_arrange_apps", Arguments: args})
		if err != nil || result.IsError {
			t.Fatalf("result = %+v, %v", result, err)
		}

		got, ok := result.StructuredContent.(map[string]any)
		if !ok || got["backup"] == "" {
			t.Fatalf("content = %+v", result.StructuredContent)
		}

		delete(got, "backup")

		return got
	}

	call(map[string]any{"kind": "glance", "favourite": []string{"Weather"}})

	got := call(map[string]any{"kind": "glance", "order": []string{"Stress"}, "favourite": []string{"Steps"}, "unfavourite": []string{"Weather"}})

	testdump.CheckJSON(t, got, "6f0599ff18c0df23f3feff38fa545c677be24caa950623ac858332376af86301")
}

func TestAppsMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	client := newMCPContractClient(t)

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"watch_apps":             "4061a58e432ea63588cf4e8ee658538071564f77a8f6940177a6932d26e817f0",
		appSettingsTool:          "d6e220625d51592838191144c76ee65dcca8bf69da0ae7a9fe756a1c945580cc",
		appSchemaTool:            "7ff45b6a51cd5cc5bf2bceb4d5f0697f8c4e0ab5c69d27290c9ca3f59ce245b8",
		"watch_set_app_settings": "93e21af0e3d05a47df1dfc14a7550f5786d6c6421c84d6a43d05c10ab0f2fa6b",
		"watch_set_app_hidden":   "8150262ec1f40ecbe1292efb3a7aee1b7cf24128b599b862f4a93ab988e823de",
		"watch_arrange_apps":     "b03a9c641efe9150206f1f1589e476d30f8ac59957d60244b1b6e929c0ef30d0",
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
