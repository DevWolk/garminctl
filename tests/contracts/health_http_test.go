package contracts

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	healthFixtureDayURL = "/api/health/day?date=2000-01-02"
	emptyFixtureMode    = "empty"
)

func TestActivityHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate the process cache directory
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, path string
		empty      bool
		status     int
		hash       string
	}{
		{name: "decoded activities", path: "/api/health/activities?wait=1", status: 200, hash: "6efaacfd0ac437c57e041b2f625fa02d74df98237c0d8aae569e1d4e05a36604"},
		{name: "empty activities", path: "/api/health/activities?wait=1", empty: true, status: 200, hash: "6a4d086f763e723a70dd42b0ceed984087e6789bd5789bb733646261503cd05b"},
		{name: "activity detail", path: "/api/health/activities/fixture.fit", status: 200, hash: "d20c979d6eb47527f4879e5f32688b37d52907089f2bf0fc0c4266b9e447c19c"},
		{name: "export gpx", path: "/api/health/activities/fixture.fit/export", status: 200, hash: "80ec66d8725d7414807d3f28cf5766e1916cd0dfebfeff570ded3ecd73fb4201"},
		{name: "export csv", path: "/api/health/activities/fixture.fit/export?format=csv", status: 200, hash: "2dd58072fa70bbd4f3b5185784f7d726c1f38a94323fb2b331c497f5737580d7"},
		{name: "export unknown format", path: "/api/health/activities/fixture.fit/export?format=kml", status: 400, hash: "017370a100818f3ebe36ad2ba7afde95d846600442caf9439b7fda3a3a451fc7"},
		{name: "invalid activity name", path: "/api/health/activities/bad..fit", status: 400, hash: "f1140f0490e18b802a0d75490f9a0154e1bcac81bbaad0331c5898436b3c8d74"},
		{name: "no FIT file", path: "/api/health/activities/invalid.FIT", status: 422, hash: "d0b6e975f8eda57d61465f8a6a2879c91b9d1b99015c76cf39fc095356b44d9e"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)
			testdump.HealthCLIEnvironment(t, "")

			root := testdump.HealthRoot(t)
			if test.empty {
				root = testdump.Root(t)
			}

			ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
			header, data := contractAnswer(t, ts, http.MethodGet, test.path, "", test.status)

			if strings.Contains(test.path, "/export") {
				data = fmt.Appendf(nil, "%s\n%s\n%s", header.Get("Content-Type"), header.Get("Content-Disposition"), data)
			}

			testdump.CheckDigest(t, testdump.NormalizeHealthDates(data), test.hash)
		})
	}
}

// Nothing here comes from the watch, so all of it works without one.
func TestHealthHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate the process cache directory
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, method, path, body, mode string
		status                         int
		hash                           string
	}{
		{name: "daily two", method: http.MethodGet, path: "/api/health/daily?days=2", status: 200, hash: "f7364a11ce1b4ef5cba53188c035f7a25bbf4cd5c8656b5c54826f06d36dba38"},
		{name: "daily default", method: http.MethodGet, path: "/api/health/daily?days=0", status: 200, hash: "e94ccc9da6b8f23f6863a36adb7de3abad8ed24c5c9e3ca8a5727cb971296bf2"},
		{name: "daily long range", method: http.MethodGet, path: "/api/health/daily?days=15", status: 200, hash: "b879220b84d981ee91107c1cef20aa7b14e45426ff2034cc52a9c865d11fd4cc"},
		{name: "daily row errors", method: http.MethodGet, path: "/api/health/daily?days=2", mode: "daily error", status: 200, hash: "84ddebf4013ed78e9f3ad29f9886f0eb051ab49645c43069ee1dcc74c4e307e3"},
		{name: "day series", method: http.MethodGet, path: healthFixtureDayURL, status: 200, hash: "147ee70a2519cbeb0fac407a75f44ad7fcb74849a4a8a7c8f7ed758b15fc0a05"},
		{name: "day partial", method: http.MethodGet, path: healthFixtureDayURL, mode: "partial day", status: 200, hash: "351012c26dd2b1486f6fa8aff6fdc3ea71f875471ee6868c6e6596f3bef38117"},
		{name: "day empty", method: http.MethodGet, path: healthFixtureDayURL, mode: emptyFixtureMode, status: 200, hash: "6b2ae963a7ff65e66f2a08da1907680d8656b47f09a5959e26f0d33f60b6313c"},
		{name: "invalid day", method: http.MethodGet, path: "/api/health/day?date=wrong", status: 400, hash: "a551dbdf82a03543736bf9e164a8461860c777e62761d358df28f9176e7581f0"},
		{name: "missing profile", method: http.MethodGet, path: healthFixtureDayURL, mode: "missing profile", status: 500, hash: "73b49bf2d7d55b00db3a291eb40e96636c877aa406539943c13858eb6e122813"},
		{name: "fitness extras", method: http.MethodGet, path: healthExtrasPath, status: 200, hash: "937a74d970b0873f987fb09bec0503191edb700512ddea175c00742af958157f"},
		{name: "empty extras", method: http.MethodGet, path: healthExtrasPath, mode: emptyFixtureMode, status: 200, hash: "0d9ebc2a930c0e9c94663feaa92691ef4490285fedce5f82120a05c56edc1d37"},
		{name: "partial extras", method: http.MethodGet, path: healthExtrasPath, mode: "partial extras", status: 200, hash: "8e4b47e71d825566fce1266b468ffadb0198c625c61aadc6dfae5c912251ec3e"},
		{name: "log weight", method: http.MethodPost, path: healthWeightPath, body: `{"kg":70.5}`, status: 200, hash: "0be5db28e3e9d802f2b7d1b995c5e33b74ad2f0855307b7d944705ab24d47cd8"},
		{name: "invalid weight", method: http.MethodPost, path: healthWeightPath, body: `{"kg":19}`, status: 400, hash: "a40a21987eac1147b5babfe9b22c115eecfb391299d2b73ae6dfc8ea09a0b422"},
		{name: "invalid weigh-in day", method: http.MethodGet, path: "/api/health/weight?date=wrong", status: 400, hash: "a551dbdf82a03543736bf9e164a8461860c777e62761d358df28f9176e7581f0"},
		{name: "missing weigh-in", method: http.MethodDelete, path: "/api/health/weight?date=2000-01-02&id=77", status: 404, hash: "56681e211df35c30930fbb912caa25e3f1e321db059e178ed09d640dee281dc9"},
		{name: "invalid water", method: http.MethodPost, path: "/api/health/hydration", body: `{"ml":0}`, status: 400, hash: "98ca13fbaf260be53b4f5ed973dd4837bbcb64e1b0c72bd192aaa56b6e5fdc38"},
		{name: "unknown goals", method: http.MethodGet, path: "/api/health/goals?status=missing", status: 400, hash: "593f738a47bdf0c95936c863d176b2d4993d2b67954f3f92a246fb863f78020b"},
		{name: "invalid list day", method: http.MethodGet, path: "/api/connect/activities?from=wrong", status: 400, hash: "820f767ab65a42141e07a0b963eebb9fc0d301017452e5eb2e89cc98745ba1ae"},
		{name: "empty edit", method: http.MethodPut, path: connectActivityPath, body: `{}`, status: 400, hash: "48ba847b62ad3db62842b81f13376be980ff86be76ed2c5f11bc34836970fbf6"},
		{name: "unknown activity type", method: http.MethodPut, path: connectActivityPath, body: `{"type":"missing"}`, status: 400, hash: "6ec7b7d7dba0df5e623401d138c534bee17c271e57ac70cc7036ce7154e3d4f2"},
		{name: "no sets", method: http.MethodPut, path: "/api/connect/activities/1001/sets", body: `{"sets":[]}`, status: 400, hash: "38bfca38e9bdbc4ba45eb06c2ac52a718679262f036bcbec9595a16b14ce8e79"},
		{name: "import of another file", method: http.MethodPost, path: "/api/connect/import?name=ride.txt", body: `x`, status: 400, hash: "6a9c18b5762be98a3cec2cd64692343d09be152660b3b134f5a1e131b1c82f81"},
		{name: "trailing weight JSON", method: http.MethodPost, path: healthWeightPath, body: `{"kg":70} {}`, status: 400, hash: contractTrailingJSONHash},
		{name: "connect activities", method: http.MethodGet, path: "/api/connect/activities?limit=5&type=running", status: 200, hash: "2b46c07d111d0e68d132405fd82fe009ae7d0694d81f52f490769c63343a4778"},
		{name: "connect activity", method: http.MethodGet, path: connectActivityPath, status: 200, hash: "b938f44ced30c9308a860d150fadef23ddc2e23375b40880ba982eaff580facc"},
		{name: "connect activity bad id", method: http.MethodGet, path: "/api/connect/activities/abc", status: 400, hash: contractBadIDHash},
		{name: "connect edit", method: http.MethodPut, path: connectActivityPath, body: `{"rpe":5}`, status: 200, hash: "b938f44ced30c9308a860d150fadef23ddc2e23375b40880ba982eaff580facc"},
		{name: "connect sets", method: http.MethodPut, path: "/api/connect/activities/1001/sets", body: `{"sets":[{"reps":10}]}`, status: 200, hash: "b938f44ced30c9308a860d150fadef23ddc2e23375b40880ba982eaff580facc"},
		{name: "connect delete", method: http.MethodDelete, path: connectActivityPath, status: 200, hash: "a6be5674a763f3621e0fa9b6bcf0859fe8665986a437dc9aff07e226f4b0329c"},
		{name: "connect import", method: http.MethodPost, path: "/api/connect/import?name=ride.tcx", body: `<TrainingCenterDatabase></TrainingCenterDatabase>`, status: 200, hash: "2c1099fd76ba023df9e38f0b16486b2504e148546ccd22ee0f7e7154e43c756f"},
		{name: "hydration", method: http.MethodPost, path: "/api/health/hydration", body: `{"ml":300,"date":"2000-01-02"}`, status: 200, hash: "1d68e71788241c2d4d96f409384b0e4bed369a58ae5d6cfa420b43b85f017263"},
		{name: "weigh-ins", method: http.MethodGet, path: "/api/health/weight?date=2000-01-02", status: 200, hash: "a0846f28dc96ff03044baef0912d07c30d728906e19521c0da9fd5ccc436d42a"},
		{name: "delete weigh-in", method: http.MethodDelete, path: "/api/health/weight?date=2000-01-02&id=5001", status: 200, hash: "09b2b9ec237bb181035e9d9c676eaf429d5466c3a0bae2f36037c63a37ff2b83"},
		{name: "delete weigh-in without id", method: http.MethodDelete, path: "/api/health/weight?date=2000-01-02", status: 400, hash: "443614d69d88eb04fe85957ee49c57a7f01e42eca192b12d47ee89391e8b0c8b"},
		{name: "goals", method: http.MethodGet, path: "/api/health/goals?status=past", status: 200, hash: "7d64a106e01712e0cf5df66317b09e28f39dedbcde390826cc448b1d4b9c550a"},
		{name: "challenges", method: http.MethodGet, path: "/api/health/challenges", status: 200, hash: "43ef54c22b03253c3eb18d0d6f8cadcc433b5ad7ab5e9eca683808545475fd3f"},
		{name: "gear", method: http.MethodGet, path: "/api/gear", status: 200, hash: "934fb33e864efbb9038f05b3e13532447cea529cd557b73f1489591d6f5aafa3"},
		{name: "gear unlink", method: http.MethodDelete, path: "/api/gear/g1/activities/1001", status: 200, hash: "0c888033ce93feb54fe9f23e7c42c2a50801ac40382f505b32e89440fc9bb2b3"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)
			testdump.HealthCLIEnvironment(t, test.mode)

			_, data := contractAnswer(t, serveContractRoot(t, noWatch), test.method, test.path, test.body, test.status)
			testdump.CheckDigest(t, testdump.NormalizeHealthDates(data), test.hash)
		})
	}
}

// contractAnswer sends one request and returns the headers and the body of its
// answer, which has the status.
func contractAnswer(t *testing.T, ts *contractServer, method, path, body string, status int) (http.Header, []byte) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("status=%d body=%s error=%v", resp.StatusCode, data, err)
	}

	return resp.Header, data
}

func TestHealthHTTPRefusesGPXWithoutPositions(t *testing.T) { //nolint:paralleltest // isolates the process cache directory
	testdump.HealthEnvironment(t)
	isolateContractAccount(t)

	root := testdump.Root(t)
	if err := os.WriteFile(filepath.Join(root, "GARMIN", "Activity", "indoor.fit"), testdump.IndoorActivity(t), 0o600); err != nil {
		t.Fatal(err)
	}

	ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/api/health/activities/indoor.fit/export", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(data), "no GPS positions") {
		t.Fatalf("status=%d body=%s error=%v", resp.StatusCode, data, err)
	}
}
