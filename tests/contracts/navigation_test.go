package contracts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	waitingGPXPath     = "Garmin/NewFiles/" + testdump.NavigationWaiting
	navigationSendTool = "navigation_send_gpx"
	navigationRemove   = "navigation_remove"
)

func TestNavigationMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{"navigation_list": "b50ee5437fcda4316086fc331b5504e7cd1d5cf259825860ed93bd0580f5c2d5", navigationSendTool: "d6dc89f3ba992ba28ec9b18099215f11c8082f040976175c389c5c0137975461", navigationRemove: "4754c0a67625d7bb756a818f0aedbdef2d13f4e7091137d2c801178bf4063ee1"})
}

func TestNavigationMCPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process state
	gpx := base64.StdEncoding.EncodeToString([]byte(testdump.NavigationGPX))

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args, hash string
	}{
		{name: "list", tool: "navigation_list", args: `{}`, hash: "1c2b3d3c65b039c121caaa712682d3d00c4b9b6350300643e9dc86e885eae84c"},
		{name: "send new", tool: navigationSendTool, args: `{"name":"Park loop.gpx","data":"` + gpx + `"}`, hash: "2cb6f30625292e54097134f33754449ef074577b89d77b0b29e6d4ce67ec1eb3"},
		{name: "send clash", tool: navigationSendTool, args: `{"name":"waiting.gpx","data":"` + gpx + `"}`, hash: "09e77d5bd032ca25758bae19ec6826cfd51c1c02745c6638f3e468599ddf1388"},
		{name: "send invalid", tool: navigationSendTool, args: `{"name":"x.gpx","data":"` + base64.StdEncoding.EncodeToString([]byte(`<gpx><wpt lat="99" lon="0"/></gpx>`)) + `"}`, hash: "10045a48b98fbf201e7cb8331b7bd9369d764836751579d8b2c8ffe098061c95"},
		{name: "remove preview", tool: navigationRemove, args: `{"path":"Garmin/Location/Lctns.fit","size":1}`, hash: "572207fc364cd4c9b48d78e8912ea7544d5621897df1e3e6fab693e0ad7fb8de"},
		{name: "remove changed", tool: navigationRemove, args: `{"path":"` + waitingGPXPath + `","size":1,"confirm":true}`, hash: "771ca95a2fb218541ddf282c9920c3698db22b7a1c9304487131d86666ef9c97"},
		{name: "remove unlisted", tool: navigationRemove, args: `{"path":"GARMIN/Settings/Settings.fit","size":1,"confirm":true}`, hash: "42e96ae136653daf3b895bf4ab237173c58910071acafd8ff469e5ed7a591d76"},
		{name: "remove listed", tool: navigationRemove, args: `{"path":"` + waitingGPXPath + `","size":` + jsonInt(len(testdump.NavigationGPX)) + `,"confirm":true}`, hash: "6049585b90b5499b08c41dd2dbeb3b00939f7248270a725c03df3467bda4186b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := testdump.NavigationRoot(t)
			client := newMCPContractClientWithOpener(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

func TestNavigationHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process state
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, method, path, body string
		status                   int
		hash                     string
	}{
		{name: "list", method: http.MethodGet, path: "/api/navigation", status: 200, hash: "f8b1c683ae5b0850b417ed2525907978ab37b1673bf3a505418862b9eb00dc7b"},
		{name: "send new", method: http.MethodPost, path: "/api/navigation/gpx?name=Park%20loop.gpx", body: testdump.NavigationGPX, status: 200, hash: "adcc6adf580c786f232987eee38f92cd165f44ee58eb1dfa4705d144121f1cb0"},
		{name: "send invalid", method: http.MethodPost, path: "/api/navigation/gpx?name=x.gpx", body: `<!DOCTYPE gpx><gpx/>`, status: 500, hash: "450b84f46840e4bf918639f252060e6545b2b542e27af207737988944100ccd6"},
		{name: "remove without size", method: http.MethodDelete, path: "/api/navigation?path=" + waitingGPXPath, status: 400, hash: "059759832b3287af76385f15e4a89dc545756bcb882809c20ae8aa77e9c8e028"},
		{name: "remove listed", method: http.MethodDelete, path: "/api/navigation?path=" + waitingGPXPath + "&size=" + jsonInt(len(testdump.NavigationGPX)), status: 200, hash: "bfda63806a7da7195c7d43cff99c6212e7a789940d447603e6a3ddb77922daea"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := testdump.NavigationRoot(t)
			ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

			req, err := http.NewRequestWithContext(t.Context(), test.method, ts.URL+test.path, bytes.NewBufferString(test.body))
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

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
