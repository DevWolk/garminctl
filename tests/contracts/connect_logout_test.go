package contracts

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestCloudLogoutOverHTTPDeletesTheSavedSession(t *testing.T) { //nolint:paralleltest // The fixture redirects process config/cache environment.
	testdump.HealthEnvironment(t)
	testdump.ConnectCLIEnvironment(t, "")

	if _, err := os.Stat(gc.DefaultStorePath()); err != nil {
		t.Fatal(err)
	}

	root := testdump.ConnectRoot(t)
	ts := serveContractRoot(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/api/cloud/logout", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout status=%d", resp.StatusCode)
	}

	if _, err := os.Stat(gc.DefaultStorePath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the session survived sign-out: %v", err)
	}
}
