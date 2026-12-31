package contracts

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/settings"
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
		{name: "default", tool: settingsReadTool, args: map[string]any{}, hash: "95ed7ea455367510003b90d4faba3ba44ed98628163b00751cc92e142c9ad850"},
		{name: "all too large", tool: settingsReadTool, args: map[string]any{"includeUnknown": true}, hash: "9fc9d41f0386a3e94a7eaced22683c6c909869f523d764299c0ea0e6680cbabf"},
		{name: "named message", tool: settingsReadTool, args: map[string]any{settingsMessageKey: settingsMessage}, hash: "1d49bcf97b90ae520a7c800d4fd25722e080e482b9542a15398acffea5e4aba6"},
		{name: "numeric message", tool: settingsReadTool, args: map[string]any{settingsMessageKey: "2"}, hash: "1d49bcf97b90ae520a7c800d4fd25722e080e482b9542a15398acffea5e4aba6"},
		{name: "message case", tool: settingsReadTool, args: map[string]any{settingsMessageKey: "DEVICESETTINGS"}, hash: "3b7a575e1c0ce1843f7da02c51016fdd50d10c7eb74ddc73a2a218317a0924c7"},
		{name: "data screens", tool: settingsScreenTool, args: map[string]any{}, hash: "5a5aa698cc7469c5f5c2524c26f1c3fea93349a15703d8cd91b28a37e61d85d3"},
		{name: "settings schema", tool: settingsSchemaTool, args: map[string]any{settingsMessageKey: settingsMessage}, hash: "338d4dddeba2c2c13a7f9893863442e459a2e76d88cd2ebd9b5119792c8e15e5"},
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
		settingsSchemaTool: "5ab4295163de9ec71de1a3263917342f880d9cb70e1e7b7fc37cc35f5fb98cd4",
		settingsApplyTool:  "da56c8071a445c783acd1f90d97dae3c67769b04a428d1d11c8cd3e8e24814c7",
		settingsSnapTool:   "c21756b4d0e35083d8ed345f46e4e7979784b73ffb43e077725467585edd26ed",
		settingsScreenTool: "1f09b1187f55b4abea83cf67739089d40cdb756068cc20b10041faad92ff4e16",
		settingsDiffTool:   "6e84e48955248b69a8ce1bff58601211f3b06f1100f0fa6896bec625e80601ad",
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

func TestTwoSnapshotsAreComparedWithoutTheWatch(t *testing.T) { //nolint:paralleltest // the store lies in the cache folder of the process
	isolateContractAccount(t)
	testdump.HealthEnvironment(t)

	taken := time.Date(2000, time.January, 2, 3, 4, 5, 0, time.UTC)
	ids := make([]string, 0, 2)

	for i := range 2 {
		snap, err := settings.DefaultSnapshotStore().Save(taken.Add(time.Duration(i)*time.Hour), map[string][]byte{settings.PathSettings: make([]byte, i+1)})
		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, snap.ID)
	}

	want := settings.SnapshotDiff{From: ids[0], To: ids[1], Files: []settings.FileDiff{{Path: settings.PathSettings, Change: "changed", Before: 1, After: 2}}, Fields: []settings.FieldDiff{}}

	var tool, route settings.SnapshotDiff

	callSettingsTool(t, newMCPContractClientWithOpener(t, noWatch), settingsDiffTool, map[string]any{"from": ids[0], "to": ids[1]}, &tool)

	server := serveContractRoot(t, noWatch)

	_, data := contractAnswer(t, server, http.MethodGet, "/api/settings/diff?from="+ids[0]+"&to="+ids[1], "", http.StatusOK)
	if err := json.Unmarshal(data, &route); err != nil || !reflect.DeepEqual(tool, want) || !reflect.DeepEqual(route, want) {
		t.Fatalf("tool=%+v route=%+v (%v), want %+v", tool, route, err, want)
	}

	// Compared with the watch it is needed.
	contractAnswer(t, server, http.MethodGet, "/api/settings/diff?from="+ids[0], "", http.StatusServiceUnavailable)
}
