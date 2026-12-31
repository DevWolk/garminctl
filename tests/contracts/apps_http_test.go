package contracts

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

// appsHost knows the settings form of the synthetic watch face.
func appsHost(t *testing.T) container.Host {
	t.Helper()

	host := contractHost(t)
	testdump.AppForm(t, filepath.Join(host.Cache, "appsettings"))

	return host
}

func newAppsContractServer(t *testing.T) *contractServer {
	t.Helper()
	host := appsHost(t)
	dev, _ := testdump.Apps(t)

	return serveContractRoot(t, host, func(context.Context) (device.Device, error) { return dev, nil })
}

func TestAppsHTTPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, method, path, body string
		status                   int
		hash                     string
	}{
		{name: "apps list", method: http.MethodGet, path: "/api/apps", status: http.StatusOK, hash: "8e723d149ae1e3095e6cca8bdc81bc47f0501e4ed15ede9550ddc2c78afe2039"},
		{name: "settings", method: http.MethodGet, path: "/api/apps/" + testdump.AppRef + "/settings", status: http.StatusOK, hash: "3466e8bf92ae136f833585b6335e7283d2de9b6d286e12e785c2b77efbcf261a"},
		{name: "apps schema", method: http.MethodGet, path: "/api/apps/" + testdump.AppRef + "/schema", status: http.StatusOK, hash: "19164b4a8b236683d0f71b1c4e4ac32f655a4be8b68a83393ace1af9e7505370"},
		{name: "set", method: http.MethodPut, path: "/api/apps/" + testdump.AppRef + "/settings", body: `{"values":{"Mode":"Night"}}`, status: http.StatusOK, hash: "8f178532d85c406aab7ec0555f293c3d5567b73745989f85f188356df3006429"},
		{name: "pending", method: http.MethodGet, path: "/api/apps/pending", status: http.StatusOK, hash: "810c583659cda67630af94024742e19dbbeb16b6b866ec01563f8862231e56f4"},
		{name: "missing app", method: http.MethodGet, path: "/api/apps/missing/settings", status: http.StatusNotFound, hash: "2ab5a48351d9bfb3f6a58f40d95e77b9457056fe1c194023fe56a0597c38992c"},
		{name: "read only", method: http.MethodPut, path: "/api/apps/" + testdump.AppRef + "/settings", body: `{"values":{"Locked":2}}`, status: http.StatusBadRequest, hash: "5bbbc5b2e8f3866ddd4eef5ffc16c957877b882507f1d2b7a198776e2c361b3d"},
		{name: "unknown setting", method: http.MethodPut, path: "/api/apps/" + testdump.AppRef + "/settings", body: `{"values":{"Missing":2}}`, status: http.StatusBadRequest, hash: "0ae7e5fc396d9e236d83cf71a1b4ce391f1e9ceb37387d0d34dcb6d2736451af"},
		{name: "no values", method: http.MethodPut, path: "/api/apps/" + testdump.AppRef + "/settings", body: `{"values":{}}`, status: http.StatusBadRequest, hash: "767c85da2be8dc7ccc229678e9b37d615678b757492f077c0c92b923a648ee8d"},
		{name: "remove unknown", method: http.MethodDelete, path: "/api/apps/missing", status: http.StatusNotFound, hash: "214b072ad62fb877b2711129b0d6ea48cc4baa1354476f66fa91ffc6dfaa9f94"},
		{name: "hide unknown", method: http.MethodPut, path: "/api/apps/missing/hidden", body: `{"hidden":true}`, status: http.StatusNotFound, hash: "5150d3077d16c34ffb4c4de5c8a5adc32970c687fa4dc79f72a8d2f1d85c6a5a"},
		{name: "arrange unknown kind", method: http.MethodPut, path: appsArrangePath, body: `{"kind":"missing","order":["Run"]}`, status: http.StatusBadRequest, hash: "0939d62aab0793245ce91b3d50252afda444b0e87a9af1fdad4af97bffcd861d"},
		{name: "arrange unknown entry", method: http.MethodPut, path: appsArrangePath, body: `{"kind":"activity","order":["missing"]}`, status: http.StatusNotFound, hash: "77a33b98494c748698b11a6e5b90d5257cfc19cec30d86581c4e5a6488a0d3e8"},
		{name: "arrange twice", method: http.MethodPut, path: appsArrangePath, body: `{"kind":"activity","order":["Run","Run"]}`, status: http.StatusBadRequest, hash: "80d0c72ed3c1fbb3142949f1bce02df4cf495825f88762d956052ec4b9bcbd76"},
		{name: "remove", method: http.MethodDelete, path: "/api/apps/" + testdump.AppRef, status: http.StatusOK, hash: "638ef5b9be4d10043c4ba7412c318c701bb22ceeebbd2c2bb42e965ae08aa419"},
		{name: "invalid PRG", method: http.MethodPost, path: "/api/apps/install", body: "invalid", status: http.StatusBadRequest, hash: "585e1aff76041f09c227d2a594bbbb92a75b94cb7d3e06ccb47f2457c09d769c"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			ts := newAppsContractServer(t)

			checkHTTPContract(t, ts, test.method, test.path, test.body, test.status, test.hash)
		})
	}
}

// TestAppsArrangeHTTPAddsUp queues an order with a favourite, then hides
// another entry; the replies name a timestamped backup, so the queue is checked.
func TestAppsArrangeHTTPAddsUp(t *testing.T) {
	t.Parallel()

	ts := newAppsContractServer(t)

	for _, change := range []struct{ path, body string }{
		{appsArrangePath, `{"kind":"glance","order":["Stress"],"favourite":["Weather","Steps"]}`},
		{appsArrangePath, `{"kind":"glance","order":["Calendar"],"before":"Weather","unfavourite":["Steps"]}`},
		{"/api/apps/glance:Calendar/hidden", `{"hidden":true}`},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, ts.URL+change.path, strings.NewReader(change.body))
		if err != nil {
			t.Fatal(err)
		}

		response, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = response.Body.Close()

		if response.StatusCode != http.StatusOK {
			t.Fatalf("PUT %s: status %d", change.path, response.StatusCode)
		}
	}

	checkHTTPContract(t, ts, http.MethodGet, "/api/apps/pending", "", http.StatusOK, "c4b1b277fbbdb8b791b14ccc05858ec6956ecd1c192831b6101625a4502bf6f4")
}
