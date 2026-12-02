package contracts

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

const (
	healthFixtureDayURL = "/api/health/day?date=2000-01-02"
	emptyFixtureMode    = "empty"
)

func TestHealthHTTPContracts(t *testing.T) { //nolint:paralleltest // cases isolate the process cache directory
	for _, test := range []struct { //nolint:paralleltest // cases isolate process state
		name, method, path, body, mode string
		empty                          bool
		status                         int
		hash                           string
	}{
		{name: "decoded activities", method: http.MethodGet, path: "/api/health/activities?wait=1", status: 200, hash: "6efaacfd0ac437c57e041b2f625fa02d74df98237c0d8aae569e1d4e05a36604"},
		{name: "empty activities", method: http.MethodGet, path: "/api/health/activities?wait=1", empty: true, status: 200, hash: "6a4d086f763e723a70dd42b0ceed984087e6789bd5789bb733646261503cd05b"},
		{name: "activity detail", method: http.MethodGet, path: "/api/health/activities/fixture.fit", status: 200, hash: "d20c979d6eb47527f4879e5f32688b37d52907089f2bf0fc0c4266b9e447c19c"},
		{name: "export gpx", method: http.MethodGet, path: "/api/health/activities/fixture.fit/export", status: 200, hash: "80ec66d8725d7414807d3f28cf5766e1916cd0dfebfeff570ded3ecd73fb4201"},
		{name: "export csv", method: http.MethodGet, path: "/api/health/activities/fixture.fit/export?format=csv", status: 200, hash: "2dd58072fa70bbd4f3b5185784f7d726c1f38a94323fb2b331c497f5737580d7"},
		{name: "export unknown format", method: http.MethodGet, path: "/api/health/activities/fixture.fit/export?format=kml", status: 400, hash: "25281a2747af9cf402cd24c06173c963e72e064aaeb4838c8057861a4ca08273"},
		{name: "invalid activity name", method: http.MethodGet, path: "/api/health/activities/bad..fit", status: 500, hash: "f1140f0490e18b802a0d75490f9a0154e1bcac81bbaad0331c5898436b3c8d74"},
		{name: "daily two", method: http.MethodGet, path: "/api/health/daily?days=2", status: 200, hash: "f7364a11ce1b4ef5cba53188c035f7a25bbf4cd5c8656b5c54826f06d36dba38"},
		{name: "daily default", method: http.MethodGet, path: "/api/health/daily?days=0", status: 200, hash: "e94ccc9da6b8f23f6863a36adb7de3abad8ed24c5c9e3ca8a5727cb971296bf2"},
		{name: "daily long range", method: http.MethodGet, path: "/api/health/daily?days=15", status: 200, hash: "b879220b84d981ee91107c1cef20aa7b14e45426ff2034cc52a9c865d11fd4cc"},
		{name: "daily row errors", method: http.MethodGet, path: "/api/health/daily?days=2", mode: "daily error", status: 200, hash: "84ddebf4013ed78e9f3ad29f9886f0eb051ab49645c43069ee1dcc74c4e307e3"},
		{name: "day series", method: http.MethodGet, path: healthFixtureDayURL, status: 200, hash: "c306a3ecc8eae2bce601d26a5cb7a8eece4719a82ee111fb3792fb8fd435389a"},
		{name: "day partial", method: http.MethodGet, path: healthFixtureDayURL, mode: "partial day", status: 200, hash: "7afb16639049fdb356ade503c587c6bb6d03df868efca164142177df9a92c12c"},
		{name: "day empty", method: http.MethodGet, path: healthFixtureDayURL, mode: emptyFixtureMode, status: 200, hash: "6b2ae963a7ff65e66f2a08da1907680d8656b47f09a5959e26f0d33f60b6313c"},
		{name: "invalid day", method: http.MethodGet, path: "/api/health/day?date=wrong", status: 500, hash: "a551dbdf82a03543736bf9e164a8461860c777e62761d358df28f9176e7581f0"},
		{name: "missing profile", method: http.MethodGet, path: healthFixtureDayURL, mode: "missing profile", status: 500, hash: "73b49bf2d7d55b00db3a291eb40e96636c877aa406539943c13858eb6e122813"},
		{name: "fitness extras", method: http.MethodGet, path: "/api/health/extras", status: 200, hash: "937a74d970b0873f987fb09bec0503191edb700512ddea175c00742af958157f"},
		{name: "empty extras", method: http.MethodGet, path: "/api/health/extras", mode: emptyFixtureMode, status: 200, hash: "0d9ebc2a930c0e9c94663feaa92691ef4490285fedce5f82120a05c56edc1d37"},
		{name: "partial extras", method: http.MethodGet, path: "/api/health/extras", mode: "partial extras", status: 200, hash: "8e4b47e71d825566fce1266b468ffadb0198c625c61aadc6dfae5c912251ec3e"},
		{name: "log weight", method: http.MethodPost, path: "/api/health/weight", body: `{"kg":70.5}`, status: 200, hash: "0be5db28e3e9d802f2b7d1b995c5e33b74ad2f0855307b7d944705ab24d47cd8"},
		{name: "invalid weight", method: http.MethodPost, path: "/api/health/weight", body: `{"kg":19}`, status: 500, hash: "a40a21987eac1147b5babfe9b22c115eecfb391299d2b73ae6dfc8ea09a0b422"},
		{name: "trailing weight JSON", method: http.MethodPost, path: "/api/health/weight", body: `{"kg":70} {}`, status: 400, hash: contractTrailingJSONHash},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdump.HealthEnvironment(t)
			testdump.HealthCLIEnvironment(t, test.mode)

			root := testdump.HealthRoot(t)
			if test.empty {
				root = testdump.Root(t)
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

			if strings.HasSuffix(req.URL.Path, "/export") {
				data = fmt.Appendf(nil, "%s\n%s\n%s", resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), data)
			}

			testdump.CheckDigest(t, testdump.NormalizeHealthDates(data), test.hash)
		})
	}
}
