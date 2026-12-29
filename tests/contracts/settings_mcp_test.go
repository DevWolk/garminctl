package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	settingsMessageKey = "message"
	settingsReadTool   = "watch_settings"
	settingsSchemaTool = "watch_settings_schema"
	settingsApplyTool  = "watch_set_settings"
	settingsMessage    = "deviceSettings"
	settingsFITPath    = "GARMIN/Settings/Settings.fit"
	settingsSnapTool   = "watch_settings_snapshot"
	settingsDiffTool   = "watch_settings_diff"
	settingsScreenTool = "watch_data_screens"
	settingsVerifyTool = "watch_settings_verify"
	settingsChangesKey = "changes"
)

func TestSettingsMCPContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	root := testdump.Root(t)
	testdump.ActivityProfile(t, root)
	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	for _, test := range []struct {
		name, tool string
		args       map[string]any
		hash       string
	}{
		{name: "default", tool: settingsReadTool, args: map[string]any{}, hash: "435dedc8db1e4a2af3b9db0185dc4e6ea005237352fa830ca1497015db08d1fd"},
		{name: "all too large", tool: settingsReadTool, args: map[string]any{"includeUnknown": true}, hash: "265bed61050a3501a489548080f194bdad807c44a214396e561f79630fabbffd"},
		{name: "named message", tool: settingsReadTool, args: map[string]any{settingsMessageKey: settingsMessage}, hash: "1d49bcf97b90ae520a7c800d4fd25722e080e482b9542a15398acffea5e4aba6"},
		{name: "numeric message", tool: settingsReadTool, args: map[string]any{settingsMessageKey: "2"}, hash: "1d49bcf97b90ae520a7c800d4fd25722e080e482b9542a15398acffea5e4aba6"},
		{name: "message case", tool: settingsReadTool, args: map[string]any{settingsMessageKey: "DEVICESETTINGS"}, hash: "498f1e8b975f4ae9496188a40a34a7088467f1458d55572cea4faf2a9717d516"},
		{name: "data screens", tool: settingsScreenTool, args: map[string]any{}, hash: "5a5aa698cc7469c5f5c2524c26f1c3fea93349a15703d8cd91b28a37e61d85d3"},
		{name: "settings schema", tool: settingsSchemaTool, args: map[string]any{settingsMessageKey: settingsMessage}, hash: "fcf4dbf35ce94bca4aae499a365b1448705bf7708fd1781872c280bece33d032"},
		{name: "schema error", tool: settingsSchemaTool, args: map[string]any{settingsMessageKey: contractMissing}, hash: "deb119063faeefac3af4d5f9a51c291777de3a271f056c37c4f577b2e1518eb4"},
		{name: "empty apply", tool: settingsApplyTool, args: map[string]any{settingsChangesKey: []any{}}, hash: "24a17f542817b9155900f527cac1f51d544818b179d03c77f195469f6a448fc8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: test.args})
			if err != nil {
				t.Fatal(err)
			}

			testdump.CheckJSON(t, result, test.hash)
		})
	}

	schemas := map[string]string{
		settingsReadTool:   "e4d9153032bc94a62073da49d5ec6c0a0dfc1fcdb6c4892adfe46456856669fe",
		settingsSchemaTool: "899386e1fb7892873a91c03e84268a5fd489f0bd2a97474a44df676a32e4c3c3",
		settingsApplyTool:  "fc3b38aae2138dea9d521949357630b60b20466a5d9206715c85307e85d7e499",
		settingsSnapTool:   "c21756b4d0e35083d8ed345f46e4e7979784b73ffb43e077725467585edd26ed",
		settingsScreenTool: "b37dcd8f7d2a39152db1e90970bedcd7d9e72f66484087849bf821bfdac86444",
		settingsDiffTool:   "c7b19c8251eca88c71b4e92a85f43ace5570722e3c4be46a606d3b87c1346554",
		settingsVerifyTool: "d889e156303a25130f129f843ed2da3cca8869f456f1567c6c477188c60aa781",
	}

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, tool := range tools.Tools {
		if _, ok := schemas[tool.Name]; ok {
			t.Run(tool.Name+" schema", func(t *testing.T) { t.Parallel(); testdump.CheckJSON(t, tool, schemas[tool.Name]) })
		}
	}
}

func TestSettingsMCPApplyContract(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	root := testdump.Root(t)
	if err := os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		t.Fatal(err)
	}

	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: settingsApplyTool, Arguments: map[string]any{
		settingsChangesKey: []any{map[string]any{"mesg": "2", "field": "58", "value": 1500}},
	}})
	if err != nil || result.IsError {
		t.Fatalf("apply result=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}

	data = testdump.NormalizePendingPath(t, data)
	testdump.CheckDigest(t, data, "2b57d744282eaaf1801f0b8951518344b58ab9cad51ab260613decc0337577e3")
}

func TestSettingsMCPDryRunWritesNothing(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	root := testdump.Root(t)

	newFiles := filepath.Join(root, "GARMIN", "NewFiles")
	if err := os.Mkdir(newFiles, 0o750); err != nil {
		t.Fatal(err)
	}

	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: settingsApplyTool, Arguments: map[string]any{
		settingsChangesKey: []any{map[string]any{"mesg": "2", "field": "58", "value": 1500}},
		"dryRun":           true,
	}})
	if err != nil || result.IsError {
		t.Fatalf("dry run result=%+v error=%v", result, err)
	}

	var got struct {
		DryRun  bool   `json:"dryRun"`
		Path    string `json:"path"`
		Changes []any  `json:"changes"`
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, &got); err != nil || !got.DryRun || got.Path != "" || len(got.Changes) != 1 {
		t.Fatalf("dry run content=%s error=%v", data, err)
	}

	entries, err := os.ReadDir(newFiles)
	if err != nil || len(entries) != 0 {
		t.Fatalf("dry run left %d files in NewFiles, error=%v", len(entries), err)
	}
}

func TestSettingsMCPSnapshotDiffVerifyAndFind(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	root := testdump.Root(t)
	if err := os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		t.Fatal(err)
	}

	isolateContractAccount(t)
	client := newMCPContractClientForRoot(t, root)

	var snap struct {
		Snapshot struct {
			ID string `json:"id"`
		} `json:"snapshot"`
		Saved []string `json:"saved"`
	}

	callSettingsTool(t, client, settingsSnapTool, map[string]any{}, &snap)

	if snap.Snapshot.ID == "" || len(snap.Saved) == 0 || snap.Saved[0] != snap.Snapshot.ID {
		t.Fatalf("snapshot = %+v", snap)
	}

	var diff struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Files []any  `json:"files"`
	}

	callSettingsTool(t, client, settingsDiffTool, map[string]any{}, &diff)

	if diff.From != snap.Snapshot.ID || diff.To != "watch" || len(diff.Files) != 0 {
		t.Fatalf("diff = %+v", diff)
	}

	callSettingsTool(t, client, settingsApplyTool, map[string]any{settingsChangesKey: []any{map[string]any{"mesg": "2", "field": "58", "value": 1500}}}, nil)

	var verify struct {
		Plans []struct {
			Pending bool `json:"pending"`
		} `json:"plans"`
	}

	callSettingsTool(t, client, settingsVerifyTool, map[string]any{}, &verify)

	if len(verify.Plans) == 0 || !verify.Plans[0].Pending {
		t.Fatalf("verify = %+v", verify)
	}

	var found struct {
		Rows []struct {
			Field string `json:"field"`
		} `json:"rows"`
	}

	callSettingsTool(t, client, settingsReadTool, map[string]any{"find": "BACKLIGHT"}, &found)

	if len(found.Rows) == 0 || !strings.Contains(strings.ToLower(found.Rows[0].Field), "backlight") {
		t.Fatalf("find rows = %+v", found.Rows)
	}
}

func callSettingsTool(t *testing.T, client *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("%s result=%+v error=%v", tool, result, err)
	}

	if out == nil {
		return
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s content=%s error=%v", tool, data, err)
	}
}
