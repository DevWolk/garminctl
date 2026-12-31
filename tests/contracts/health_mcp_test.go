package contracts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/paths"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	activityDetailTool = "activity_detail"
	activityExportTool = "activity_export"
)

func TestHealthMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{"activities_list": "a26900c6eb781a15c6123a82c61aa02b2e0585e094907acc53f02eef4c303f92", activityDetailTool: "52f2e537ecdefa30ac5789b391d82a88e3c6f73fecbe1b475346134e77fa07b6", activityExportTool: "d17d7cccd1b9be45e335e5b0606425a7d580de1c085a9488918b817f7dc66982", "health_daily": "07254d2d2773764cfcb6bece47c80a882da50ac0073ba4a4e0ea298338e8b15c", "health_history": "6915a3e1f6d570f7ccfde9e0fca3a441aa4c7aa131cd6d2f7b02196ff16053be", "health_extras": "46273524089714d3b948d043423509495fd6dae6c01db60419bca283f72c7436", "health_log_weight": "5c0f68b7625e9f366a301b53cb4d1937c215dece87e12822cd74e2837bfb1ca9", "health_day": "74e47abc848574fd7d0781a3ceda93e15f02adb42c3040932aaaf4c93b836cce"})
}

func TestActivityMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, hash string
	}{
		{name: "activity list", tool: "activities_list", args: `{"limit":1}`, hash: "83f61d3b34f8ad66aa1bf075ca1efe9df253ac1cd68629312aac5c2ae49c4a6a"},
		{name: "track detail", tool: activityDetailTool, args: `{"file":"fixture.fit","points":2}`, hash: "b24086bfc0bf6559670f3c0e8eb202f974a94c353a0b8a271e25b896cc87c7d8"},
		{name: "laps only", tool: activityDetailTool, args: `{"file":"fixture.fit","points":-1}`, hash: "51853596e838a8c9efde5ac8d472f8620783a30142f1ac63dcb4c540b2f2377e"},
		{name: "invalid activity", tool: activityDetailTool, args: `{"file":"bad..fit"}`, hash: "aa0e78cdd24b1dc6ad3997cfe24f18a21b376610eeca7d30c83b79ca8bd63018"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, healthContractClient(t, ""), test.tool, test.args), test.hash)
		})
	}
}

func TestHealthMCPContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, mode string
		hash                   string
	}{
		{name: "daily metrics", tool: "health_daily", args: `{"days":2}`, hash: "7c8539bb62fd0ac51508909a64aee19117cc4dc38400d512a069a6aa70a29634"},
		{name: "range history", tool: "health_history", args: `{"days":3}`, hash: "e6366333c6e7195f7a0e4299bd3bb41ee7078f7029cf50326dff2427b83b6b21"},
		{name: "daily errors", tool: "health_daily", args: `{"days":2}`, mode: "daily error", hash: "d56721a548ffb0527bda13b4f5588526d551beaaf471cd8ce76de3820e7fa998"},
		{name: "intraday series", tool: "health_day", args: `{"date":"2000-01-02"}`, hash: "b83c713fe9840dd21834b5a5f030846cc0fc981f17aaf12f596a16088d76c8c9"},
		{name: "intraday partial", tool: "health_day", args: `{"date":"2000-01-02"}`, mode: "partial day", hash: "25ad0e0ef46b60f2a70e28dc0df97cab6165125a23c60a58bc08083531657f18"},
		{name: "fitness", tool: "health_extras", args: `{}`, hash: "7b98d439ff4951d78ebb39495f6b4304c349e69de0a5c3757393eb7a4c1daf3a"},
		{name: "weight write", tool: "health_log_weight", args: `{"kg":70.5}`, hash: "f485dc8af15acc0aff5208f53ee06df0ecf803db28a9845c35015eccb5143464"},
		{name: "bad weight", tool: "health_log_weight", args: `{"kg":401}`, hash: "3a024f00a7c2282d51b1c23a0c15cf4f1f26e393922a5b0f45372a03a8698622"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.CheckDigest(t, callHealthTool(t, accountContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
	}
}

// TestHealthExportContracts pins activity_export results and the files it
// writes. The cache folder is replaced so the digest does not depend on it.
func TestHealthExportContracts(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, args, hash string
	}{
		{name: "gpx", args: `{"file":"fixture.fit"}`, hash: "39e5c7f7ce4bbaf9f13f9b365433f8c5b3e4fc59ef6350606b9e1d65ccd2287e"},
		{name: "tcx", args: `{"file":"fixture.fit","format":"tcx"}`, hash: "d9b3621fb515ccfa647e2e6ec92dc3601a06692a0ba293d845bd604de1bbf6bd"},
		{name: "csv", args: `{"file":"fixture.fit","format":"CSV"}`, hash: "80ba1fcc68ca6ceb8e0fcdb0dc063291167d3f9d04fc7ed221cd46f3fb667132"},
		{name: "second copy", args: `{"file":"fixture.fit","format":"csv"}`, hash: "dc0cffdbfaa20f8b5a96ce2fd575bb5ae74ffa9e5b4ee8c7f31b3f47ead40294"},
		{name: "unknown format", args: `{"file":"fixture.fit","format":"kml"}`, hash: "f5f46dc95d5fd2e4e3fac532d48b81d727030f7edf398487bcfb3a9022f26e32"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := healthContractClient(t, "")

			calls := 1
			if test.name == "second copy" {
				calls = 2
			}

			var data []byte

			for range calls {
				result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: activityExportTool, Arguments: json.RawMessage(test.args)})
				if err != nil {
					t.Fatal(err)
				}

				if data, err = json.Marshal(result); err != nil {
					t.Fatal(err)
				}

				data = append(data, exportedFile(t, result)...)
			}

			testdump.CheckDigest(t, maskCache(t, data), test.hash)
		})
	}
}

// maskCache replaces the cache folder with <cache> at both JSON escape levels
// (structured content and the text copy) and writes the export folder with
// forward slashes, so the digest is the same on Windows.
func maskCache(t *testing.T, data []byte) []byte {
	t.Helper()

	once, err := json.Marshal(paths.Cache())
	if err != nil {
		t.Fatal(err)
	}

	twice, err := json.Marshal(string(bytes.Trim(once, `"`)))
	if err != nil {
		t.Fatal(err)
	}

	for _, p := range [][]byte{bytes.Trim(twice, `"`), bytes.Trim(once, `"`)} {
		data = bytes.ReplaceAll(data, p, []byte("<cache>"))
	}

	for _, sep := range []string{`\\\\`, `\\`} {
		data = bytes.ReplaceAll(data, []byte("<cache>"+sep+"exports"+sep), []byte("<cache>/exports/"))
	}

	return data
}

// exportedFile returns the file an activity_export result names, or nothing
// for an error result.
func exportedFile(t *testing.T, result *mcp.CallToolResult) []byte {
	t.Helper()

	if result.IsError {
		return nil
	}

	var out struct {
		Path string `json:"path"`
	}

	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(out.Path, filepath.Join(paths.Cache(), "exports")) {
		t.Fatalf("export path %q is outside the exports folder", out.Path)
	}

	data, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// callHealthTool calls one tool and returns the result with fixture dates
// normalized.
func callHealthTool(t *testing.T, client *mcp.ClientSession, tool, args string) []byte {
	t.Helper()

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}

	return testdump.NormalizeHealthDates(data)
}

// accountContractClient serves the health fixture account on a computer without a
// watch.
func accountContractClient(t *testing.T, mode string) *mcp.ClientSession {
	t.Helper()

	testdump.HealthEnvironment(t)
	testdump.HealthCLIEnvironment(t, mode)

	return newMCPContractClientWithOpener(t, noWatch)
}

// healthContractClient serves the health fixture root with the activity index
// already built.
func healthContractClient(t *testing.T, mode string) *mcp.ClientSession {
	t.Helper()

	testdump.HealthEnvironment(t)
	testdump.HealthCLIEnvironment(t, mode)
	root := testdump.HealthRoot(t)

	open := func(context.Context) (device.Device, error) { return device.NewDirFS(root) }

	// Decode the activities first, so the tools answer from the cache.
	runtime := app.NewRuntime(t.Context(), open)
	_, err := runtime.Activities.Activities(t.Context(), true)

	if err := errors.Join(err, runtime.Close(t.Context())); err != nil {
		t.Fatal(err)
	}

	return newMCPContractClientWithOpener(t, open)
}

func TestTodaysHealthResourceNeedsNoWatch(t *testing.T) { //nolint:paralleltest // isolates process cache paths
	result, err := accountContractClient(t, "").ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "garminctl://health/today"})
	if err != nil {
		t.Fatal(err)
	}

	testdump.CheckDigest(t, testdump.NormalizeHealthDates([]byte(result.Contents[0].Text)), "3ec26ecf376645ec6d49801d06769c2ac1d8fd5421351c6c94f47462b2d52932")
}
