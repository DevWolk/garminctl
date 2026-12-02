package contracts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/containers/upkeep"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	freeSpaceTool      = "watch_free_space"
	satelliteUpdate    = "satellite_data_update"
	removeUpdateFile   = "watch_remove_update_file"
	upkeepCrashesRoute = "/api/upkeep/crashes"
)

// copiedTo matches the copy folder in structured output and in the escaped
// text copy of an MCP result.
var copiedTo = regexp.MustCompile(`"copiedTo":\s*"(?:[^"\\]|\\.)*"|\\"copiedTo\\":\\"(?:[^"\\]|\\\\\\\\)*\\"`)

func maskCopies(data []byte) []byte {
	return copiedTo.ReplaceAllFunc(data, func(m []byte) []byte {
		if bytes.HasPrefix(m, []byte(`\"`)) {
			return []byte(`\"copiedTo\":\"<cache>\"`)
		}

		return []byte(`"copiedTo":"<cache>"`)
	})
}

// upkeepEnvironment gives each case its own cache and offline services, and
// stages the fixture update file on the watch.
func upkeepEnvironment(t *testing.T) string {
	t.Helper()

	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)

	previous := upkeep.SatelliteHTTPClient
	upkeep.SatelliteHTTPClient = &http.Client{Transport: testdump.SatelliteTransport{TB: t}}

	previousUpdates := updates.HTTPClient
	updates.HTTPClient = testdump.UpdateEnvironment(t, "")

	t.Cleanup(func() {
		upkeep.SatelliteHTTPClient = previous
		updates.HTTPClient = previousUpdates
	})

	root := testdump.UpkeepRoot(t)

	if err := os.WriteFile(filepath.Join(root, "GARMIN", "RemoteSW", "GUPDATE.GCD"), []byte(testdump.UpdatePayload), 0o600); err != nil {
		t.Fatal(err)
	}

	return root
}

func TestUpkeepMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{
		"watch_crash_reports": "6bb40b1c679bc9bbf8cf7896477bccb037618e1e646166de979601cedcd3a92d",
		"watch_storage":       "a6e596e7be023f09c6440d22ff2c6021b8c93d236a331e901de2d33abda1ac15",
		freeSpaceTool:         "5f4d8a32fde87e84609bdbe723facb7a5f64b4e8d2b6f80989d679bd76a7182d",
		"satellite_data":      "b8ec97329879feac60775894920c19ea59d0857b218c875b431e39c9629e020e",
		satelliteUpdate:       "dbd8fb76bce43b484c3f92b702b7e08aae53916ff786027fb94f5741a5fb6945",
		removeUpdateFile:      "d7011f8d4bf4e68052e8737f490e2c4f3c336d5c8c5f700ca5219cfb6da2ff1d",
	})
}

func TestUpkeepMCPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process state
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, hash string
	}{
		{name: "crashes", tool: "watch_crash_reports", args: `{}`, hash: "9fa98dcd44ffe61c531050b5e134e4a1c8d6e023efd540c05786a4a4fc913768"},
		{name: "storage", tool: "watch_storage", args: `{}`, hash: "eafdd00d3152693bacdc0f5d7a1236769227b98a45adfd2ab32a53d2ae5e5943"},
		{name: "free space preview", tool: freeSpaceTool, args: `{}`, hash: "09b6f9b2c1f1f3d80dafa79cc922cd3a981d2aa0bdf52f407159be89206baaaf"},
		{name: "free space", tool: freeSpaceTool, args: `{"confirm":true}`, hash: "66590e3e852d5dbcf402ff6b56528350360d3f4a04fcb00b93b403308ba195b0"},
		{name: "satellite", tool: "satellite_data", args: `{}`, hash: "72a097fefa168648908cc73fce88fac9eb7c765eb1afa9d8139c7bbff4b6e2de"},
		{name: "satellite update", tool: satelliteUpdate, args: `{}`, hash: "53971f6c97015e7d571d2c18c9851e0afe7a54f72589edc583a449d432b6210e"},
		{name: "update file preview", tool: removeUpdateFile, args: `{"partNumber":"` + testdump.UpdatePart + `"}`, hash: "48ef4db039e250f172b92aceab5b197f65b9096e7cdd187d9a96e4d50f896a3b"},
		{name: "update file", tool: removeUpdateFile, args: `{"partNumber":"` + testdump.UpdatePart + `","confirm":true}`, hash: "6ee315843f212557e6d9d32682253b151b45f1e358816f1503c1e2e8e22131a3"},
		{name: "update file not offered", tool: removeUpdateFile, args: `{"partNumber":"006-NONE","confirm":true}`, hash: "71541ae5341f7b41a3a16a052d52d6962caa828ad000b21aac38a0eb0cbcdbb0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := upkeepEnvironment(t)
			client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}

			testdump.CheckDigest(t, maskCopies(data), test.hash)
		})
	}
}

func TestUpkeepHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process state
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, method, path string
		status             int
		hash               string
	}{
		{name: "crashes", method: http.MethodGet, path: upkeepCrashesRoute, status: 200, hash: "91ffe9580c1e3d019ce6200d3dbc14422163e83f45832fe6895609645e75bc4c"},
		{name: "storage", method: http.MethodGet, path: "/api/upkeep/storage", status: 200, hash: "9688001d822ea715e16d5c0f677491394972c5c7c6596203a1f071458e025d47"},
		{name: "free space", method: http.MethodPost, path: "/api/upkeep/free-space", status: 200, hash: "6aa627d2bb1da139131b9dba30cd7bff7cdb28ba3b1c51787ed2dd550b0325a4"},
		{name: "satellite", method: http.MethodGet, path: "/api/upkeep/satellite", status: 200, hash: "14aef4ee869f11c03cc40cfddd708d3cbb02847017770ab38a97863162827e32"},
		{name: "satellite update", method: http.MethodPost, path: "/api/upkeep/satellite", status: 200, hash: "a4b91d867f2acab79639ccc20dc728f53d59e48e1b907d1fbd6817d5133cd1c4"},
		{name: "update file without part", method: http.MethodDelete, path: "/api/updates/software", status: 400, hash: "51a2dd31e3f53604ee75f00f6fc95b77794e67691fe383f9d1c3e799d4d94c4e"},
		{name: "update file", method: http.MethodDelete, path: "/api/updates/software?part=" + testdump.UpdatePart, status: 200, hash: "374a20c2ebdf16f1f92298404099313ec1858ac295f5889be5eeaa718d08d1dd"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := upkeepEnvironment(t)
			ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			req, err := http.NewRequestWithContext(t.Context(), test.method, ts.URL+test.path, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			data, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != test.status {
				t.Fatalf("status=%d body=%s error=%v", resp.StatusCode, data, err)
			}

			testdump.CheckDigest(t, maskCopies(bytes.TrimSpace(data)), test.hash)
		})
	}
}
