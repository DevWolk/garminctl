package contracts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestStoreHTTPContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, path, fail string
		connected        bool
		status           int
		hash             string
	}{
		{name: "offline list", path: "/api/store", status: http.StatusOK, hash: "22e1d6db3bc2ae8d5e48d69ad2c94f6f47f5b8a2135b3703d37505f506b37af0"},
		{name: "connected list", path: "/api/store", connected: true, status: http.StatusOK, hash: "31938e41696362fbd8f1e607989bc34f5d0c34f93439926aa5c935eb47b017bf"},
		{name: "offline detail", path: "/api/store/apps/" + testdump.StoreAppID, status: http.StatusOK, hash: "96ba1244fc8182a2a3d9b2aa2fe23cc6bc32b9dfed2caca1a55646880c003c73"},
		{name: "connected detail", path: "/api/store/apps/" + testdump.StoreAppID, connected: true, status: http.StatusOK, hash: "e12ec6407fa03523b3e45c89cd0e4a4275a31ea7841ede815baaeaaa32aed717"},
		{name: storeFilteredSearchCase, path: "/api/store?q=face&type=watchface&page=2", connected: true, status: http.StatusOK, hash: "42cab0084fa520c511beb880b0d7839eb08f0851634efdd115dc055f892c1617"},
		{name: "invalid page defaults", path: "/api/store?page=bad", status: http.StatusOK, hash: "22e1d6db3bc2ae8d5e48d69ad2c94f6f47f5b8a2135b3703d37505f506b37af0"},
		{name: "unknown type", path: "/api/store?type=missing", status: http.StatusBadRequest, hash: "11ff0083067c7f0bd3eb2ab5f51a95b580ab75c76c1811e16feefb0020dd26fe"},
		{name: "unknown sort", path: "/api/store?sort=missing", status: http.StatusBadRequest, hash: "c4c7338d0adaad6b098c887861ea22193644908f2c9bebe6c17e489a903f388e"},
		{name: "negative page", path: "/api/store?page=-1", status: http.StatusBadRequest, hash: "80d4180b16c2c580add449b1d9451ccb072d76e8d22e319ab60654a9df32e0ca"},
		{name: "invalid app id", path: "/api/store/apps/a_b", status: http.StatusBadRequest, hash: "c351d5a700ae188374e81d7e00034c4475e98c416093d01253fe05eba60f6bec"},
		{name: "reviews unavailable", path: "/api/store/apps/" + testdump.StoreAppID, connected: true, fail: "/apps/" + testdump.StoreAppID + "/reviews", status: http.StatusOK, hash: "ce80d923c27a27df9178e89a27133558536c6e0edaa3a622f660c0bbcc2cb2d8"},
		{name: "browse unavailable", path: "/api/store", fail: "/apps", status: http.StatusInternalServerError, hash: "4fe69e6b27cda04068fdc954a0aadae95721dd7bf4aebac4586780ac2794dbf4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := &testdump.StoreRequests{FailPath: test.fail}
			ts, _, opens := newStoreContractServer(t, fixture, test.connected)

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+test.path, nil)
			if err != nil {
				t.Fatal(err)
			}

			response, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()

			data, err := io.ReadAll(response.Body)
			if err != nil || response.StatusCode != test.status {
				t.Fatalf("status=%d body=%s error=%v", response.StatusCode, data, err)
			}

			wantOpens := int32(0)
			if test.connected {
				wantOpens = 1
			}

			if opens.Load() != wantOpens {
				t.Fatalf("store opened a watch: opens=%d want=%d", opens.Load(), wantOpens)
			}

			if test.name == storeFilteredSearchCase {
				fixture.CheckPage(t, 24, 48)
			}

			testdump.CheckDigest(t, data, test.hash)
		})
	}
}

func TestStoreHTTPIgnoresUnavailableXML(t *testing.T) {
	t.Parallel()

	ts, root, opens := newStoreContractServer(t, new(testdump.StoreRequests), true)

	if err := os.Remove(filepath.Join(root, "GARMIN", "GarminDevice.xml")); err != nil {
		t.Fatal(err)
	}

	// The open Session still holds the file until its caches are dropped.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/api/refresh", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh status=%d", resp.StatusCode)
	}

	var view store.View

	req, err = http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/api/store", nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("store without XML status=%d", response.StatusCode)
	}

	if err := json.NewDecoder(response.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}

	if len(view.Apps) != 2 || !view.Apps[0].Installed || view.Apps[0].HasSettings != nil || opens.Load() != 1 {
		t.Fatalf("without XML: view=%+v opens=%d", view, opens.Load())
	}
}

func newStoreContractServer(t *testing.T, fixture *testdump.StoreRequests, connected bool) (*contractServer, string, *atomic.Int32) {
	t.Helper()
	host := contractHost(t)
	host.Transport = fixture
	root := testdump.Root(t)
	opens := new(atomic.Int32)

	ts := serveContractRoot(t, host, func(context.Context) (device.Device, error) {
		opens.Add(1)
		return device.NewDirFS(root)
	})
	if connected {
		connectContractWatch(t, ts)
	}

	return ts, root, opens
}
