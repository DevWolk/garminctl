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
	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	activitiesTool     = "activities_list"
	activityDetailTool = "activity_detail"
	activityExportTool = "activity_export"
)

func TestHealthMCPToolContracts(t *testing.T) {
	t.Parallel()

	checkToolContracts(t, map[string]string{activitiesTool: "bde215e7a8995914b9307993fe95ae330ad929dc7607a5ace702f8f5d1be5cec", activityDetailTool: "e1e8bcb361758395178c2753d8c03ccfbc1e7acabb10087a3e466dae000205e6", activityExportTool: "d17d7cccd1b9be45e335e5b0606425a7d580de1c085a9488918b817f7dc66982", "health_daily": "73fb4be962877f14659a18b7d7932e0901f8a64aa83190ecaf172da09512382a", "health_history": "fc0c3e97cfb5188d81da87c7c9f5152f44dcace07f6613a798e134a5444091d3", "health_extras": "6051de8e4f41296342a3efd0794988a7fc02858862eb67a9020b6bfb8efc3ee8", "health_log_weight": "5c0f68b7625e9f366a301b53cb4d1937c215dece87e12822cd74e2837bfb1ca9", "health_day": "ca7e69a8f6e2402470e6c852a0dae2f28e3bcc2c42b83ca9341ffa7ef27cebe7"})
}

func TestActivityMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, args, hash string
	}{
		{name: "activity list", tool: activitiesTool, args: `{"limit":1}`, hash: "c174ebd1d485e3cee1f0dc4fe3b67ef4e11c80a23931fb4aa284d195eeb915d7"},
		{name: "activities of some days", tool: activitiesTool, args: `{"from":"2000-01-01","to":"2000-01-03"}`, hash: "2a495f88fed65b0d53bd1013505408c21ad117f1312f4b17a954fdab1236a344"},
		{name: "activities of a bad day", tool: activitiesTool, args: `{"from":"yesterday"}`, hash: "2cf8cb5ce3d9e484e58db1fcf62115bbf792b8c10c8b12f7eada91ee0ec0b1dc"},
		{name: "track detail", tool: activityDetailTool, args: `{"file":"fixture.fit","points":2}`, hash: "91cbd12cec5be977240fae9d2f81a5c3d398ae5f19a3f88951438f07e5a3b3de"},
		{name: "laps only", tool: activityDetailTool, args: `{"file":"fixture.fit","points":-1}`, hash: "a3dacc8abd2a46709a2c520db9effeb157975d70763076055cc3c1f145cbc1ca"},
		{name: "invalid activity", tool: activityDetailTool, args: `{"file":"bad..fit"}`, hash: "aa0e78cdd24b1dc6ad3997cfe24f18a21b376610eeca7d30c83b79ca8bd63018"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			testdump.CheckDigest(t, callHealthTool(t, healthContractClient(t, ""), test.tool, test.args), test.hash)
		})
	}
}

func TestHealthMCPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, tool, args, mode string
		hash                   string
	}{
		{name: "daily metrics", tool: "health_daily", args: `{"days":2}`, hash: "7c8539bb62fd0ac51508909a64aee19117cc4dc38400d512a069a6aa70a29634"},
		{name: "range history", tool: "health_history", args: `{"days":3}`, hash: "5da35d10aff457bbd10ab78ba9117a66d136193852d869b2f6acca9e94e79d4d"},
		{name: "history that cannot be read", tool: "health_history", args: `{"days":3}`, mode: "history error", hash: "4e117976f95a6f2370fa5bbf40931c5814a3214528785990b33a4d33a0890edc"},
		{name: "daily errors", tool: "health_daily", args: `{"days":2}`, mode: "daily error", hash: "d8672567b8731ad336670c16810ec0d77c11840b4617d50318975e2599641728"},
		{name: "intraday series", tool: "health_day", args: `{"date":"2000-01-02"}`, hash: "4b84f5a05e63cd4edfdce5d88d8d644e4ceea4623f4f189baddf037146405f94"},
		{name: "intraday partial", tool: "health_day", args: `{"date":"2000-01-02"}`, mode: "partial day", hash: "79afee651f1c5a56185ca3b71a94f4639b200aee9f6ab29f7b7b4507da4e36b1"},
		{name: "fitness", tool: "health_extras", args: `{}`, hash: "8c15e96b4fc715d92c91ffb415ccc09b2710a8c406b9ff9fc14715954092f5c2"},
		{name: "weight write", tool: "health_log_weight", args: `{"kg":70.5}`, hash: "f485dc8af15acc0aff5208f53ee06df0ecf803db28a9845c35015eccb5143464"},
		{name: "bad weight", tool: "health_log_weight", args: `{"kg":401}`, hash: "3a024f00a7c2282d51b1c23a0c15cf4f1f26e393922a5b0f45372a03a8698622"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			testdump.CheckDigest(t, callHealthTool(t, accountContractClient(t, test.mode), test.tool, test.args), test.hash)
		})
	}
}

// TestHealthExportContracts pins activity_export results and the files it
// writes. The cache folder is replaced so the digest does not depend on it.
func TestHealthExportContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, args, hash string
	}{
		{name: "gpx", args: `{"file":"fixture.fit"}`, hash: "39e5c7f7ce4bbaf9f13f9b365433f8c5b3e4fc59ef6350606b9e1d65ccd2287e"},
		{name: "tcx", args: `{"file":"fixture.fit","format":"tcx"}`, hash: "f3214aef08a74732368668063cd78147a9f63eedc41c54ede192b93ca507bde6"},
		{name: "csv", args: `{"file":"fixture.fit","format":"CSV"}`, hash: "80ba1fcc68ca6ceb8e0fcdb0dc063291167d3f9d04fc7ed221cd46f3fb667132"},
		{name: "second copy", args: `{"file":"fixture.fit","format":"csv"}`, hash: "dc0cffdbfaa20f8b5a96ce2fd575bb5ae74ffa9e5b4ee8c7f31b3f47ead40294"},
		{name: "unknown format", args: `{"file":"fixture.fit","format":"kml"}`, hash: "f5f46dc95d5fd2e4e3fac532d48b81d727030f7edf398487bcfb3a9022f26e32"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			client, cache := healthContractClientAndCache(t, "")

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

				data = append(data, exportedFile(t, cache, result)...)
			}

			testdump.CheckDigest(t, maskCache(t, cache, data), test.hash)
		})
	}
}

// maskCache replaces the cache folder with <cache> at both JSON escape levels
// (structured content and the text copy) and writes the export folder with
// forward slashes, so the digest is the same on Windows.
func maskCache(t *testing.T, cache string, data []byte) []byte {
	t.Helper()

	once, err := json.Marshal(cache)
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
func exportedFile(t *testing.T, cache string, result *mcp.CallToolResult) []byte {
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

	if !strings.HasPrefix(out.Path, filepath.Join(cache, "exports")) {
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

	host := signedInHost(t, testdump.HealthClient(t, mode))

	return newMCPContractClientWithOpener(t, host, noWatch)
}

// healthContractClient serves the health fixture root with the activity index
// already built.
func healthContractClient(t *testing.T, mode string) *mcp.ClientSession {
	t.Helper()

	client, _ := healthContractClientAndCache(t, mode)

	return client
}

func healthContractClientAndCache(t *testing.T, mode string) (client *mcp.ClientSession, cache string) {
	t.Helper()

	host, open := healthHost(t, mode)

	return newMCPContractClientWithOpener(t, host, open), host.Cache
}

// healthHost signs in to the health fixture account on a computer that has decoded the
// activities of the watch which open gives.
func healthHost(t *testing.T, mode string) (container.Host, watchsession.Opener) {
	t.Helper()

	host := signedInHost(t, testdump.HealthClient(t, mode))
	root := testdump.HealthRoot(t)
	open := func(context.Context) (device.Device, error) { return device.NewDirFS(root) }

	runtime := app.NewRuntime(t.Context(), open, host)
	_, err := runtime.Activities.Activities(t.Context(), true)

	if err := errors.Join(err, runtime.Close(t.Context())); err != nil {
		t.Fatal(err)
	}

	return host, open
}

func TestTodaysHealthResourceNeedsNoWatch(t *testing.T) {
	t.Parallel()

	result, err := accountContractClient(t, "").ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "garminctl://health/today"})
	if err != nil {
		t.Fatal(err)
	}

	testdump.CheckDigest(t, testdump.NormalizeHealthDates([]byte(result.Contents[0].Text)), "3ec26ecf376645ec6d49801d06769c2ac1d8fd5421351c6c94f47462b2d52932")
}
