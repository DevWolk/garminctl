package contracts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/containers/activities"
	"github.com/DevWolk/garminctl/internal/containers/music"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/web"
)

type trackedRootDevice struct {
	device.Device
	closes        *atomic.Int32
	settingsReads *atomic.Int32
}

// rootStoreTransport counts what the store is asked for. The record of one app comes
// from the fixture of the updates, everything else from the catalog.
type rootStoreTransport struct {
	catalog, updates http.RoundTripper
	requests         *atomic.Int32
}

func (t rootStoreTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "apps.garmin.com" {
		return t.updates.RoundTrip(req)
	}

	t.requests.Add(1)

	if strings.Contains(req.URL.Path, "/asw/apps/") {
		return t.updates.RoundTrip(req)
	}

	return t.catalog.RoundTrip(req)
}

func (d trackedRootDevice) Close() error {
	d.closes.Add(1)
	return d.Device.Close()
}

func (d trackedRootDevice) Read(ctx context.Context, path string) ([]byte, error) {
	if path == settingsFITPath {
		d.settingsReads.Add(1)
	}

	return d.Device.Read(ctx, path)
}

// ownClient shares no connections with the default client. httptest closes the idle ones of
// that one whenever a test server ends, and a connection whose answer has no body is idle
// before the caller has the answer, which then is an error.
var ownClient = &http.Client{Transport: new(http.Transport)}

// mcpOver reaches the MCP server of a running garminctl.
func mcpOver(base string) *mcp.StreamableClientTransport {
	return &mcp.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: ownClient}
}

func rootGetJSON(ctx context.Context, t *testing.T, base, path string, output any) {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := ownClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", path, response.StatusCode)
	}

	if err := json.NewDecoder(response.Body).Decode(output); err != nil {
		t.Fatal(err)
	}
}

func TestServeKeepsOneLazyWatchAcrossHTTPAndMCP(t *testing.T) {
	t.Parallel()

	fixture, root := testdump.Apps(t)
	if err := fixture.Close(); err != nil {
		t.Fatal(err)
	}

	testdump.AddMusic(t, root)
	testdump.AddHealth(t, root)

	var opens, closes, settingsReads, storeRequests atomic.Int32

	catalog := new(testdump.StoreRequests)
	host := appsHost(t)
	host.Transport = rootStoreTransport{catalog: catalog, updates: testdump.UpdateTransport(""), requests: &storeRequests}

	open := func(context.Context) (device.Device, error) {
		opens.Add(1)

		dev, err := device.NewDirFS(root)

		return trackedRootDevice{Device: dev, closes: &closes, settingsReads: &settingsReads}, err
	}

	// A guard against a hang; 10 seconds were not always enough on a CI machine.
	ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
	defer cancel()

	var network net.ListenConfig

	listener, err := network.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	base := "http://" + listener.Addr().String()
	done := make(chan struct{})

	var serveErr error

	go func() {
		defer close(done)

		serveErr = app.Server{Version: "root-test", Host: host, Open: open}.Serve(ctx, listener)
	}()

	stop := sync.OnceFunc(func() {
		cancel()

		select {
		case <-done:
			if serveErr != nil {
				t.Errorf("root shutdown: %v", serveErr)
			}
		case <-time.After(testdump.Patience):
			t.Error("root did not join server shutdown")
		}
	})
	t.Cleanup(stop)

	var identity map[string]string
	rootGetJSON(ctx, t, base, "/api/server", &identity)

	if identity["version"] != "root-test" || opens.Load() != 0 {
		t.Fatalf("identity=%v lazy opens=%d", identity, opens.Load())
	}

	var entries []listedFile
	rootGetJSON(ctx, t, base, "/api/files?path=GARMIN", &entries)

	var settingsRows struct {
		Rows []map[string]any `json:"rows"`
	}
	rootGetJSON(ctx, t, base, "/api/settings", &settingsRows)

	if len(settingsRows.Rows) == 0 {
		t.Fatal("composition root did not register the settings HTTP adapter")
	}

	var appSettings map[string]any
	rootGetJSON(ctx, t, base, "/api/apps/"+testdump.AppRef+"/settings", &appSettings)

	if appSettings["schemaSource"] != "fixture:app-schema" {
		t.Fatalf("composition root did not load the fixture app schema: %v", appSettings)
	}

	checkRootMCPReads(ctx, t, base, entries, settingsRows.Rows, appSettings)

	if storeRequests.Load() != 0 {
		t.Fatalf("a settings form on the disk still asked the store: requests=%d", storeRequests.Load())
	}

	checkRootStore(ctx, t, base, catalog)
	checkRootUpdates(ctx, t, base)
	checkRootMusic(ctx, t, base)

	if settingsReads.Load() != 1 {
		t.Fatalf("HTTP/MCP did not share the settings raw cache: reads=%d", settingsReads.Load())
	}

	checkRootWorkouts(ctx, t, base, root)
	checkRootHealth(ctx, t, base)

	if opens.Load() != 1 || closes.Load() != 0 {
		t.Fatalf("HTTP/MCP ownership: opens=%d closes=%d", opens.Load(), closes.Load())
	}

	stop()

	if closes.Load() != 1 {
		t.Fatalf("owned watch closes=%d, want 1", closes.Load())
	}
}

func checkRootMusic(ctx context.Context, t *testing.T, base string) {
	t.Helper()

	var expected music.Library
	rootGetJSON(ctx, t, base, "/api/music", &expected)

	if len(expected.Tracks) != 3 {
		t.Fatalf("root music tracks=%d", len(expected.Tracks))
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "root-music", Version: "1"}, nil)

	session, err := client.Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = session.Close() }()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: musicListTool, Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("music tool=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var actual music.Library
	if err := json.Unmarshal(data, &actual); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(expected, actual) {
		t.Fatal("HTTP/MCP music libraries differ")
	}
}

func checkRootUpdates(ctx context.Context, t *testing.T, base string) {
	t.Helper()

	var expected struct {
		Software []updates.SoftwareUpdate `json:"software"`
		Apps     []updates.AppUpdate      `json:"apps"`
	}
	rootGetJSON(ctx, t, base, "/api/updates/software", &expected.Software)
	rootGetJSON(ctx, t, base, "/api/updates/apps", &expected.Apps)

	if len(expected.Software) != 2 || len(expected.Apps) == 0 {
		t.Fatalf("root updates=%+v", expected)
	}

	session, err := mcp.NewClient(&mcp.Implementation{Name: "root-updates", Version: "1"}, nil).Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = session.Close() }()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "watch_check_updates", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("update tool=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	actual := expected

	actual.Software, actual.Apps = nil, nil
	if err := json.Unmarshal(data, &actual); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(expected, actual) {
		t.Fatal("HTTP/MCP update checks differ")
	}
}

// listedFile is an entry without its time, because Windows sets the time of a changed
// folder a moment after the change.
type listedFile struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

func checkRootMCPReads(ctx context.Context, t *testing.T, base string, expected []listedFile, settingsRows []map[string]any, appSettings map[string]any) {
	t.Helper()

	client := mcp.NewClient(&mcp.Implementation{Name: "root-test", Version: "1"}, nil)

	session, err := client.Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = session.Close() }()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "watch_list_files", Arguments: map[string]any{watchPathKey: "GARMIN"}})
	if err != nil || result.IsError {
		t.Fatalf("MCP list=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var output struct {
		Entries []listedFile `json:"entries"`
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(output.Entries, expected) {
		t.Fatalf("MCP entries=%+v HTTP entries=%+v", output.Entries, expected)
	}

	// The full list is larger than one MCP answer; compare one message.
	var wantRows []map[string]any

	for _, row := range settingsRows {
		if row["mesg"] == settingsMessage {
			wantRows = append(wantRows, row)
		}
	}

	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: settingsReadTool, Arguments: map[string]any{"includeUnknown": true, settingsMessageKey: settingsMessage}})
	if err != nil || result.IsError {
		t.Fatalf("MCP settings=%+v error=%v", result, err)
	}

	data, err = json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var rows struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}

	if len(wantRows) == 0 || !reflect.DeepEqual(rows.Rows, wantRows) {
		t.Fatal("MCP includeUnknown and HTTP settings rows differ")
	}

	checkRootMCPAppSettings(ctx, t, session, appSettings)
}

func checkRootMCPAppSettings(ctx context.Context, t *testing.T, session *mcp.ClientSession, expected map[string]any) {
	t.Helper()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: appSettingsTool, Arguments: map[string]any{"app": testdump.AppRef}})
	if err != nil || result.IsError {
		t.Fatalf("MCP app settings=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	var actual map[string]any
	if err := json.Unmarshal(data, &actual); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(actual, expected) {
		t.Fatal("MCP and HTTP app settings differ")
	}
}

func TestServeClosesRuntimeOnListenerFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var network net.ListenConfig

	listener, err := network.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	// Supply an explicit in-memory runtime to test the shell's transfer of
	// ownership without consulting any default account store.
	runtime := app.NewRuntime(ctx, nil, contractHost(t))

	if err := web.ServeRuntime(listener, runtime, web.Options{Version: contractVersion}, web.Features{}); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("closed listener error=%v", err)
	}

	if runtime.Context().Err() == nil {
		t.Fatal("listener error retained an active runtime")
	}
}

func checkRootStore(ctx context.Context, t *testing.T, base string, fixture *testdump.StoreRequests) {
	t.Helper()

	var expected, actual struct {
		Total int              `json:"total"`
		More  bool             `json:"more"`
		Apps  []map[string]any `json:"apps"`
	}

	rootGetJSON(ctx, t, base, "/api/store", &expected)
	fixture.CheckPage(t, 24, 0)

	client := mcp.NewClient(&mcp.Implementation{Name: "root-store", Version: "1"}, nil)

	session, err := client.Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = session.Close() }()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "store_search", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("store tool=%+v error=%v", result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, &actual); err != nil {
		t.Fatal(err)
	}

	// The page also shows texts and icons.
	for _, app := range expected.Apps {
		for _, key := range []string{"description", "whatsNew", "iconUrl"} {
			delete(app, key)
		}
	}

	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("HTTP store view %v, MCP %v", expected, actual)
	}
}

func checkRootWorkouts(ctx context.Context, t *testing.T, base, root string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(root, "GARMIN", "NewFiles"), 0o750); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/workouts", bytes.NewBufferString(`{"spec":`+testdump.WorkoutSpecJSON+`,"local":true}`))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ownClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var result struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("workout HTTP status=%d error=%v", resp.StatusCode, err)
	}

	testdump.NormalizePendingPath(t, []byte(result.Path))

	session, err := mcp.NewClient(&mcp.Implementation{Name: "root-workouts", Version: "1"}, nil).Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()

	out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "workout_create", Arguments: json.RawMessage(`{"spec":` + testdump.WorkoutSpecJSON + `,"local":true}`)})
	if err != nil || out.IsError {
		t.Fatalf("workout MCP=%+v error=%v", out, err)
	}

	files, err := filepath.Glob(filepath.Join(root, "GARMIN", "NewFiles", "*.FIT"))
	if err != nil || len(files) != 2 {
		t.Fatalf("workout files=%v error=%v", files, err)
	}

	for _, file := range files {
		checkRootWorkoutFile(t, file)
	}
}

func checkRootWorkoutFile(t *testing.T, file string) {
	t.Helper()

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	f, err := fit.Decode(data)
	if err != nil || len(f.MessagesByNum(26)) != 1 || len(f.MessagesByNum(27)) != 5 {
		t.Fatalf("root workout FIT: %v", err)
	}

	if f.MessagesByNum(0)[0].Value(0) != uint64(5) {
		t.Fatal("root workout file type changed")
	}
}

func checkRootHealth(ctx context.Context, t *testing.T, base string) {
	t.Helper()

	var list activities.ActivityList
	rootGetJSON(ctx, t, base, "/api/health/activities?wait=1", &list)

	if list.Total != 2 || list.Pending != 0 || len(list.Activities) != 2 || list.Activities[0].Sport == "unreadable" {
		t.Fatalf("root activity list=%+v", list)
	}

	var detail activities.ActivityDetail
	rootGetJSON(ctx, t, base, "/api/health/activities/"+testdump.HealthActivity, &detail)

	if len(detail.Points) != 6 || len(detail.Laps) != 1 {
		t.Fatalf("root activity detail=%+v", detail)
	}

	session, err := mcp.NewClient(&mcp.Implementation{Name: "root-health", Version: "1"}, nil).Connect(ctx, mcpOver(base), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()

	checkRootHealthTool(ctx, t, session, activitiesTool, map[string]any{}, &list)
	checkRootHealthTool(ctx, t, session, "activity_detail", map[string]any{"file": testdump.HealthActivity, "points": activities.PagePoints}, &detail)
}

func checkRootHealthTool(ctx context.Context, t *testing.T, session *mcp.ClientSession, tool string, args map[string]any, want any) {
	t.Helper()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("health tool %s=%+v error=%v", tool, result, err)
	}

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	expected, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}

	var gotValue, wantValue any
	if err := json.Unmarshal(data, &gotValue); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(expected, &wantValue); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Fatalf("HTTP/MCP differ for %s", tool)
	}
}
