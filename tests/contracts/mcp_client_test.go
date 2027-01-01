package contracts

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/app"
	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPTransportToolCatalogsMatch(t *testing.T) {
	t.Parallel()

	httpClient := newContractClient(t)
	stdioClient := newMCPContractClient(t)

	httpTools, err := httpClient.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	stdioTools, err := stdioClient.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(httpTools.Tools) != 92 || len(stdioTools.Tools) != 92 {
		t.Fatalf("HTTP tools=%d stdio tools=%d want=92", len(httpTools.Tools), len(stdioTools.Tools))
	}

	httpJSON, err := json.Marshal(httpTools.Tools)
	if err != nil {
		t.Fatal(err)
	}

	stdioJSON, err := json.Marshal(stdioTools.Tools)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(httpJSON, stdioJSON) {
		t.Fatal("HTTP and stdio tool definitions differ")
	}
}

func newMCPContractClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	host := contractHost(t)

	return newMCPContractClientForRoot(t, host, testdump.Root(t))
}

func newMCPContractClientForRoot(t *testing.T, host container.Host, root string) *mcp.ClientSession {
	t.Helper()
	return newMCPContractClientWithOpener(t, host, func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
}

func newMCPContractClientWithOpener(t *testing.T, host container.Host, open watchsession.Opener) *mcp.ClientSession {
	t.Helper()

	return newMCPPolicyClient(t, host, open, mcpx.Policy{})
}

// Only the I/O transport differs from ServeMCP. Account loading, runtime owners,
// feature registration and shutdown all use the production composition.
func newMCPPolicyClient(t *testing.T, host container.Host, open watchsession.Opener, policy mcpx.Policy) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), testdump.Patience)
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan struct{})

	var serveErr error

	go func() {
		defer close(done)

		serveErr = app.Server{Version: contractVersion, Policy: policy, Host: host, Open: open}.ServeMCP(ctx, st)
	}()

	var client *mcp.ClientSession

	t.Cleanup(func() {
		defer cancel()

		if client != nil {
			if err := client.Close(); err != nil {
				t.Error(err)
			}
		}

		select {
		case <-done:
			if serveErr != nil {
				t.Errorf("production MCP backend shutdown: %v", serveErr)
			}
		case <-time.After(testdump.Patience):
			cancel()
			t.Error("production MCP backend did not join")
		}
	})

	var err error

	client, err = mcp.NewClient(&mcp.Implementation{Name: contractVersion, Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	if got := client.InitializeResult().ProtocolVersion; got != "2026-07-28" {
		t.Fatalf("production stdio composition MCP protocol=%q want 2026-07-28", got)
	}

	return client
}
