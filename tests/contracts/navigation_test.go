package contracts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	waitingGPXPath     = "Garmin/NewFiles/" + testdump.NavigationWaiting
	navigationSendTool = "navigation_send_gpx"
	navigationRemove   = "navigation_remove"
	navigationCourse   = "navigation_send_course"
	navigationPlaces   = "navigation_send_places"
)

func TestNavigationMCPToolContracts(t *testing.T) { //nolint:paralleltest // the production backend reads isolated process account paths.
	checkToolContracts(t, map[string]string{navigationPlaces: "456c6031f9414fcc91810f42bfea37ede1e466e7a211f682f67aad3a04634e46", "navigation_list": "5eb55d44719b5f8809ec0b4686828132d876ed6cba6a95a6eecc94e3b0705d61", navigationSendTool: "785f6069a4c56a30b83ddf135b866b5ea60a60d895faa7e0f4e0ee201bf608a3", navigationRemove: "d695bf754db2fa15a08ed3aec5380b36fba2d15fd6c9ae451c567d809c7516ee", navigationCourse: "658d0ba04167c0cfe6b5beb1a5f0157cbe44b9313b0c71ac65e0a3109c499d15"})
}

func TestNavigationMCPContracts(t *testing.T) { //nolint:paralleltest // cases isolate process state
	gpx := base64.StdEncoding.EncodeToString([]byte(testdump.NavigationGPX))

	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, tool, args string
		courses          bool
		hash             string
	}{
		{name: "list", tool: "navigation_list", args: `{}`, hash: "d291ac7e7ed004fb3249d1208eeb6afeee77f1703e5715189d9ef23e64f9e65b"},
		{name: "send new", tool: navigationSendTool, args: `{"name":"Park loop.gpx","data":"` + gpx + `"}`, hash: "6123809ccd273a40b9dd0ad2e38389ea033faa70ff3e5784d51e404cf3f2c32f"},
		{name: "send clash", tool: navigationSendTool, args: `{"name":"waiting.gpx","data":"` + gpx + `"}`, hash: "d6efa2de75fe415ba49444b39f935729735fe9308270565cc4c9079c73f449c0"},
		{name: "send invalid", tool: navigationSendTool, args: `{"name":"x.gpx","data":"` + base64.StdEncoding.EncodeToString([]byte(`<gpx><wpt lat="99" lon="0"/></gpx>`)) + `"}`, hash: "10045a48b98fbf201e7cb8331b7bd9369d764836751579d8b2c8ffe098061c95"},
		{name: "send course", tool: navigationCourse, args: `{"name":"Park loop.gpx","data":"` + gpx + `"}`, courses: true, hash: "cd5d46ce37d6acd83b88cdf116350c82948ff90b3a4e8b850d0c1bf459e8759b"},
		{name: "send course without an input", tool: navigationCourse, args: `{"name":"Park loop.gpx","data":"` + gpx + `"}`, hash: "e54e626d67b063a75b462b65a3bc7d57281df25de0e8d6f9c6867791510733fd"},
		{name: "send places", tool: navigationPlaces, args: `{"name":"Park loop.gpx","data":"` + gpx + `"}`, hash: "a563285c49e7a26766f318dd18b5c715bbeafdfc3a9c266aa0f3994300239c85"},
		{name: "remove preview", tool: navigationRemove, args: `{"path":"Garmin/Location/Lctns.fit","size":1}`, hash: "51e2065b01968f5c2f0e1f2acf8bff220b2e4d83524be84c79b87079e6758763"},
		{name: "remove changed", tool: navigationRemove, args: `{"path":"` + waitingGPXPath + `","size":1,"confirm":true}`, hash: "771ca95a2fb218541ddf282c9920c3698db22b7a1c9304487131d86666ef9c97"},
		{name: "remove unlisted", tool: navigationRemove, args: `{"path":"GARMIN/Settings/Settings.fit","size":1,"confirm":true}`, hash: "42e96ae136653daf3b895bf4ab237173c58910071acafd8ff469e5ed7a591d76"},
		{name: "remove listed", tool: navigationRemove, args: `{"path":"` + waitingGPXPath + `","size":` + jsonInt(len(testdump.NavigationGPX)) + `,"confirm":true}`, hash: "6049585b90b5499b08c41dd2dbeb3b00939f7248270a725c03df3467bda4186b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := testdump.NavigationRoot(t)
			if test.courses {
				testdump.NavigationCourseInput(t, root)
			}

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
		noCourses                bool
		undeclared               string // the data type the watch does not declare
		status                   int
		hash                     string
	}{
		{name: "list without a course input", method: http.MethodGet, path: "/api/navigation", noCourses: true, status: 200, hash: "4f72ad79d36536eacfd1d13c62d5233db9ab44ad046172ca98bd9e1473088e45"},
		{name: "list", method: http.MethodGet, path: "/api/navigation", status: 200, hash: "f8b1c683ae5b0850b417ed2525907978ab37b1673bf3a505418862b9eb00dc7b"},
		{name: "send new", method: http.MethodPost, path: "/api/navigation/gpx?name=Park%20loop.gpx", body: testdump.NavigationGPX, status: 200, hash: "88ace8feb45664170af32f01e16bb813b1e8648ab0ba4cd013524d195debe8c3"},
		{name: "send invalid", method: http.MethodPost, path: "/api/navigation/gpx?name=x.gpx", body: `<!DOCTYPE gpx><gpx/>`, status: 400, hash: "450b84f46840e4bf918639f252060e6545b2b542e27af207737988944100ccd6"},
		{name: "send course", method: http.MethodPost, path: "/api/navigation/course?name=Park%20loop.gpx", body: testdump.NavigationGPX, status: 200, hash: "7a9e40ccfde0429b9428d3c910a1d4d520438fb9d10c98a13593d207f35e85dc"},
		{name: "send places", method: http.MethodPost, path: "/api/navigation/places?name=Park%20loop.gpx", body: testdump.NavigationGPX, status: 200, hash: "289f5eda0c3decd934fc771a759e3c14fae5090fbfb6dd591960767af4db9170"},
		{name: "send course without an input", method: http.MethodPost, path: "/api/navigation/course?name=x.gpx", body: testdump.NavigationGPX, noCourses: true, status: 422, hash: "df50cc49631c9a7ff19bc3d4aa74dec7270ec19c68fb704469ab968787e571f8"},
		{name: "send GPX without an input", method: http.MethodPost, path: "/api/navigation/gpx?name=x.gpx", body: testdump.NavigationGPX, undeclared: "GPSData", status: 422, hash: "6e108c31b86d647a391c3c86f67120aef076b7aaa3a705303feaecd7b28058ae"},
		{name: "send places without an input", method: http.MethodPost, path: "/api/navigation/places?name=x.gpx", body: testdump.NavigationGPX, undeclared: "FIT_TYPE_8", status: 422, hash: "9f623a729c563b30ab921920caac01bdae5c78e3430db90a9fa11f70ea542b15"},
		{name: "send course without a path", method: http.MethodPost, path: "/api/navigation/course?name=x.gpx", body: `<gpx><wpt lat="1" lon="2"/></gpx>`, status: 400, hash: "648212812b2dcafa2b6c351a241aa455eccb864e0548f52a310c5d45190f39f2"},
		{name: "send places without waypoints", method: http.MethodPost, path: "/api/navigation/places?name=x.gpx", body: `<gpx><rte><rtept lat="1" lon="2"/><rtept lat="1" lon="3"/></rte></gpx>`, status: 400, hash: "a959d90ac5da8df3ac5d40bee0bb05dcf16684f8a444273e0239ae74711105f7"},
		{name: "remove changed", method: http.MethodDelete, path: "/api/navigation?path=" + waitingGPXPath + "&size=1", status: 409, hash: "3997530baaf15b4b14abc83ac0380c9e88e18ad995bdd95f4d5fdb863edeb739"},
		{name: "remove unlisted", method: http.MethodDelete, path: "/api/navigation?path=GARMIN/Settings/Settings.fit&size=1", status: 400, hash: "bd5ec103e2dd2bf5573fa1ee3d84b3a1030f5c6fcc64355b8ba7b7b8cce6e26d"},
		{name: "remove without size", method: http.MethodDelete, path: "/api/navigation?path=" + waitingGPXPath, status: 400, hash: "059759832b3287af76385f15e4a89dc545756bcb882809c20ae8aa77e9c8e028"},
		{name: "remove listed", method: http.MethodDelete, path: "/api/navigation?path=" + waitingGPXPath + "&size=" + jsonInt(len(testdump.NavigationGPX)), status: 200, hash: "bfda63806a7da7195c7d43cff99c6212e7a789940d447603e6a3ddb77922daea"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := testdump.NavigationRoot(t)
			if !test.noCourses {
				testdump.NavigationCourseInput(t, root)
			}

			if test.undeclared != "" {
				undeclareDataType(t, root, test.undeclared)
			}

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

func undeclareDataType(t *testing.T, root, name string) {
	t.Helper()

	file := filepath.Join(root, "GARMIN", "GarminDevice.xml")

	data, err := os.ReadFile(file) //nolint:gosec // fixture under the test's temp dir
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, bytes.ReplaceAll(data, []byte("<Name>"+name+"</Name>"), []byte("<Name>other</Name>")), 0o600); err != nil { //nolint:gosec // fixture under the test's temp dir
		t.Fatal(err)
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
