package updatetransport_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"testing"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

// The helper checks the server this program ships, not a stand-in: a stand-in
// once hid that every successful restart was recorded as a failure.
func TestStartupCheckAcceptsTheServerOfThisProgram(t *testing.T) {
	for _, source := range []string{"", "root:/dump"} {
		t.Run(source, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("APPDATA", t.TempDir())

			address := serveProgram(t, source)
			if err := updatetransport.CheckStartupServer(t.Context(), address, "v1.2.3", mcpx.ProbeServer); err != nil {
				t.Fatal(err)
			}

			if err := updatetransport.CheckStartupServer(t.Context(), address, "v1.2.4", mcpx.ProbeServer); err == nil {
				t.Fatal("a server of another version was accepted")
			}
		})
	}
}

// Helpers up to v0.10.0 refuse any other field, and they check this version.
func TestServerIdentityIsReadableForOlderHelpers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, serveProgram(t, "")+"/api/server", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var identity struct {
		Application string `json:"application"`
		DesktopAPI  string `json:"desktopAPI"`
		Version     string `json:"version"`
	}

	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&identity); err != nil || identity.Version != "v1.2.3" {
		t.Fatalf("identity=%+v error=%v", identity, err)
	}
}

// serveProgram runs the server of this program over a fixture watch.
func serveProgram(t *testing.T, source string) string {
	t.Helper()

	root := testdump.Root(t)

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() {
		done <- app.ServeListener(ctx, listener, func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, source, false, "v1.2.3")
	}()

	t.Cleanup(func() {
		cancel()

		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	return "http://" + listener.Addr().String()
}
