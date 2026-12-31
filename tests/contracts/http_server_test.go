package contracts

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	contractVersion          = "test"
	contractOKHash           = "f9e952a6078dd131bab1fc9c7c94a923ee48bc2d0b2ebb670349397efcf5e1bb"
	contractTrailingJSONHash = "a91149e68d1e9075873e9379fce36cec342265fe2ce7993a85c1e0bd2bfee77f"
	contractBadIDHash        = "2d67d8415bc52876eb5c236fa1c08d8c5c28dea0ea09f517fbede4491b86936e"
	healthExtrasPath         = "/api/health/extras"
	healthWeightPath         = "/api/health/weight"
	connectActivityPath      = "/api/connect/activities/1001"
	updateInstallPath        = "/api/updates/software/install"
	appsArrangePath          = "/api/apps/arrangement"
	satellitePath            = "/api/upkeep/satellite"
	snapshotsPath            = "/api/settings/snapshots"
)

// contractServer drives the production composition over a real listener.
// It never constructs feature registrars or its own account/runtime owners.
type contractServer struct {
	URL    string
	client *http.Client
}

func (s *contractServer) Client() *http.Client { return s.client }

func checkHTTPContract(t *testing.T, s *contractServer, method, path, body string, status int, hash string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	response, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != status {
		t.Fatalf("status=%d body=%s error=%v", response.StatusCode, data, err)
	}

	testdump.CheckDigest(t, data, hash)
}

func connectContractWatch(t *testing.T, s *contractServer) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL+"/api/connect", nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("connect fixture status=%d", response.StatusCode)
	}
}

// contractHost is a computer of its own for one test: nobody is signed in, the cache
// is empty and no service answers.
func contractHost(t *testing.T) container.Host {
	t.Helper()

	return signedInHost(t, gc.New(filepath.Join(t.TempDir(), "account.json")))
}

// signedInHost is a contractHost with the account of client.
func signedInHost(t *testing.T, client *gc.Client) container.Host {
	t.Helper()

	return container.Host{Account: func() *gc.Client { return client }, Cache: t.TempDir(), Transport: testdump.Offline{}}
}

// contractLimit ends a test that hangs. A disk that is busy with something else
// can hold one write for many seconds.
const contractLimit = time.Minute

func serveContractRoot(t *testing.T, host container.Host, open watchsession.Opener) *contractServer {
	t.Helper()

	// Protocol clients close before the backend cleanup. Their test context is
	// already cancelled when Cleanup runs, so the backend owns a bounded lifetime.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), contractLimit)

	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	done := make(chan struct{})

	var serveErr error

	go func() {
		defer close(done)

		serveErr = app.Server{Version: contractVersion, Host: host, Open: open}.Serve(ctx, listener)
	}()

	client := &http.Client{Transport: new(http.Transport), Timeout: contractLimit}

	t.Cleanup(func() {
		client.CloseIdleConnections()
		cancel()

		select {
		case <-done:
			if serveErr != nil {
				t.Errorf("production contract backend shutdown: %v", serveErr)
			}
		case <-time.After(contractLimit):
			t.Error("production contract backend did not join")
		}
	})

	return &contractServer{URL: "http://" + listener.Addr().String(), client: client}
}

func newContractClient(t *testing.T) *mcp.ClientSession {
	t.Helper()

	root := testdump.Root(t)

	return newContractClientWithOpener(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
}

func newContractClientWithOpener(t *testing.T, open watchsession.Opener) *mcp.ClientSession {
	t.Helper()
	host := contractHost(t)

	server := serveContractRoot(t, host, open)

	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))

	client, err := mcp.NewClient(&mcp.Implementation{Name: contractVersion, Version: contractVersion}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: server.Client()}, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	t.Cleanup(func() {
		defer cancel()

		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})

	if got := client.InitializeResult().ProtocolVersion; got != "2025-11-25" {
		t.Fatalf("production HTTP MCP protocol=%q want 2025-11-25", got)
	}

	return client
}
