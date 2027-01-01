package contracts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestWatchMCPDecodeRetains400MessageLimit(t *testing.T) {
	t.Parallel()

	dev, root := testdump.Watch(t)

	builder := fit.NewBuilder(217, true)
	for i := range uint32(405) {
		if err := builder.Write(20, []fit.FieldDef{{Num: 253, Size: 4, BaseType: fit.BaseUint32}}, map[uint8]any{253: i}); err != nil {
			t.Fatal(err)
		}
	}

	watch, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()

	if err := watch.WriteFile("GARMIN/Activity/many.fit", builder.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	host := contractHost(t)
	client := newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) { return dev, nil })

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: watchDecodeTool, Arguments: map[string]any{watchPathKey: "GARMIN/Activity/many.fit"}})
	if err != nil || result.IsError {
		t.Fatalf("decode result=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var output struct {
		Messages  []fit.NamedMessage `json:"messages"`
		Truncated bool               `json:"truncated"`
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}

	if len(output.Messages) != 400 || !output.Truncated {
		t.Fatalf("decode limit: messages=%d truncated=%v", len(output.Messages), output.Truncated)
	}
}

// The tool borrows the watch for every file. Inside a lease of its own it would
// wait for itself.
func TestWatchBackupNamesItsFolder(t *testing.T) {
	t.Parallel()

	host := contractHost(t)

	ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
	defer cancel()

	result, err := newMCPContractClientForRoot(t, host, testdump.Root(t)).CallTool(ctx, &mcp.CallToolParams{Name: watchBackupTool, Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("backup result=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var output struct{ Destination string }
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}

	folder, err := filepath.Rel(host.Cache, output.Destination)
	if err != nil || !filepath.IsLocal(folder) {
		t.Fatalf("backup folder = %q, %v", output.Destination, err)
	}

	if _, err := os.Stat(filepath.Join(output.Destination, filepath.FromSlash(watchDeviceFile))); err != nil {
		t.Fatal(err)
	}
}

const (
	watchBackupTool = "watch_backup"
	watchDeviceFile = "GARMIN/GarminDevice.xml"
	watchInfoTool   = "watch_info"
	watchFilesTool  = "watch_list_files"
	watchDecodeTool = "watch_decode_fit"
	watchDeleteTool = "watch_delete_file"
	watchPathKey    = "path"
	confirmKey      = "confirm"
)

type watchMCPContractCase struct {
	name, tool           string
	args                 map[string]any
	memoryHash, httpHash string
}

func watchMCPContractCases() []watchMCPContractCase {
	return []watchMCPContractCase{
		{name: "info", tool: watchInfoTool, args: map[string]any{}, memoryHash: "a843f1ff19fddc2dc6be8d7ba67508a8480ca906ee7796123b4b4f4f262a5d77", httpHash: "5c832451eb81bf9f2af087648b60bbd7ba07a4829b901eb71c5971053c9db310"},
		{name: "files", tool: watchFilesTool, args: map[string]any{watchPathKey: "GARMIN"}, memoryHash: "91efc85b74ebfbbf45fc6dd2b62c496eb96d29a74afa05ca7935fb76baf45ce5", httpHash: "c9de54e985d57a6c9772c76a3acfda3f2c5b7b6025a4ce992ee518e733077289"},
		{name: "decode", tool: watchDecodeTool, args: map[string]any{watchPathKey: settingsFITPath, settingsMessageKey: settingsMessage}, memoryHash: "6f1278500a8f2a243e533aebd905aaa122b982f192e480769c3e9bb352471aac", httpHash: "0e41383ed3e6dc7c2de07f0b25a18dc88d1d794ab1079f2b0146fad199b3cf15"},
		{name: "decode too large", tool: watchDecodeTool, args: map[string]any{watchPathKey: settingsFITPath}, memoryHash: "e73a0b225ce3f81ff4b07cf4873e5141506ecc701a894f29b727da69ceb50d69", httpHash: "c545e1cb24a4c012786815bb90a8afb0c996a3130b57b3f0b0bfbec10358a254"},
		{name: "delete preview", tool: watchDeleteTool, args: map[string]any{watchPathKey: "GARMIN/notes.txt"}, memoryHash: "19c02faffd73bf959012999eb5fffb81cbba99ba6bcbe2adfe45d66bf0eec57d", httpHash: "a8d53d869ce52a965199ef72e603596cc6712697e5a4952a9914b878c06f6cc7"},
		{name: "delete", tool: watchDeleteTool, args: map[string]any{watchPathKey: "GARMIN/notes.txt", confirmKey: true}, memoryHash: "ca5544f6a3d4139b6eaa2efb7382c8c952f4fcb19fe2a1b89e55a8805bb73424", httpHash: "d610c5b2576af8a72b93457af29d9549b76bb14491e383fb54856e55b643e564"},
		{name: "missing file", tool: watchDecodeTool, args: map[string]any{watchPathKey: "GARMIN/missing"}, memoryHash: "b3c26b29f4b96e21d66b751f35f25a7c3f81e5a93247f7042fe5745bc0ab333a", httpHash: "0a845689ef8475140179d09e209e053f52d896405d214bf35c27cde33de04c4c"},
	}
}

func TestWatchMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range watchMCPContractCases() {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			dev, _ := testdump.Watch(t)
			host := contractHost(t)
			client := newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) { return dev, nil })
			checkMCPResultContract(t, client, test.tool, test.args, test.memoryHash)
		})
	}
}

func TestWatchMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkClientToolContracts(t, newMCPContractClient(t), watchMCPMetadata())
}

func watchMCPMetadata() map[string]string {
	return map[string]string{
		watchInfoTool:   "fcf096d66a82012dcb03f2ab87ebae6d89532cc0a8e3a7ea5649c77a21051831",
		watchFilesTool:  "0d64210ee78dbbfb32781d5b7852198386ecc5f39a6aa135470d8391383cf91a",
		watchDecodeTool: "90f773e6a39172e5077ebff104afc19cdfd485a99c12c6b1fbd7594e4e1e76a2",
		watchDeleteTool: "750ee35e63b8fa572e09ba1fbba417767f8f0248b7778aa4ae4b930af4a5783e",
		watchBackupTool: "da716dfbc982f912214d7ca9b200783171d3dd761d2a4a0156e7ad2390cf5cc8",
	}
}

// Three features write their files in the way of Garmin Connect, which sent one more. The
// tool, the resource and the route of the page tell them apart and say what they do.
func TestTheFrontEndsSayWhatWaitsForTheUnplug(t *testing.T) {
	t.Parallel()

	const sent = "c2fc782d-084e-4110-b7e3-eebf9fb072f5.FIT"

	root, host := testdump.Root(t), contractHost(t)

	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "ship", "fit", "testdata", sent))
	if err == nil {
		err = errors.Join(os.Mkdir(filepath.Join(root, "GARMIN", "NewFiles"), 0o750), os.WriteFile(filepath.Join(root, "GARMIN", "NewFiles", sent), data, 0o600))
	}

	if err != nil {
		t.Fatal(err)
	}

	client := newMCPContractClientForRoot(t, host, root)
	gpx := base64.StdEncoding.EncodeToString([]byte(`<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1"><wpt lat="1.5" lon="2.5"><name>Home</name></wpt></gpx>`))

	for tool, args := range map[string]string{
		settingsApplyTool: `{"changes":[{"mesg":"deviceSettings","field":"backlightMode","value":"off"}]}`,
		workoutCreateTool: `{"local":true,"spec":{"name":"Intervals","sport":"running","steps":[{"type":"interval","duration":"60s"}]}}`,
		navigationPlaces:  `{"name":"places.gpx","data":"` + gpx + `"}`,
	} {
		callHealthTool(t, client, tool, args)
	}

	type file struct {
		What, From string
		Changes    []string
	}

	type info struct {
		NewFiles int `json:"pendingNewFiles"`
		Pending  []file
	}

	want := info{4, []file{
		{What: "Saved places: Home", From: "garminctl"},
		{What: "Settings changes", From: "Garmin Connect", Changes: []string{
			"userProfile.elevSetting: statute → metric",
			"deviceSettings.mountingSide: right → left",
			"15 cannot be compared with the settings on the watch",
			"66 have the value already",
			"2 of another kind, which garminctl does not read",
		}},
		{What: "Settings changes", From: "garminctl", Changes: []string{"deviceSettings.backlightMode: autoBrightness → off"}},
		{What: "Workout: Intervals", From: "garminctl"},
	}}
	check := func(what string, got info) {
		t.Helper()

		slices.SortFunc(got.Pending, func(a, b file) int { return strings.Compare(a.What+a.From, b.What+b.From) })

		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}

	var tool, resource, page info

	callSettingsTool(t, client, "watch_info", nil, &tool)
	check("the tool", tool)

	read, err := client.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "garminctl://watch/summary"})
	if err == nil {
		err = json.Unmarshal([]byte(read.Contents[0].Text), &resource)
	}

	if err != nil {
		t.Fatal(err)
	}

	check("the resource", resource)

	server := serveContractRoot(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	connectContractWatch(t, server)

	_, answer := contractAnswer(t, server, http.MethodGet, "/api/files/pending", "", http.StatusOK)
	if err := json.Unmarshal(answer, &page.Pending); err != nil {
		t.Fatal(err)
	}

	page.NewFiles = len(page.Pending)
	check("the route of the page", page)
}
