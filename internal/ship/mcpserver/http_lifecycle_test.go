package mcpserver

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// longTool works until its context ends, or the test does.
type longTool struct{ started, over chan struct{} }

func (longTool) ToolProfile() string { return "long" }

func (l longTool) RegisterTools(s *mcpx.Server) {
	mcpx.AddTool(s, &mcp.Tool{Name: "long", Annotations: mcpx.ReadOnly("Long", false)}, func(ctx context.Context, _ struct{}) (struct{}, error) {
		close(l.started)

		select {
		case <-ctx.Done():
		case <-l.over:
		}

		return struct{}{}, nil
	})
}

// The end of the HTTP request that a call came with does not end the call, so the
// runtime has to.
func TestHTTPServerEndsWithItsRuntime(t *testing.T) {
	t.Parallel()

	parent, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()

	runtime := shellRuntime{lifetime: func() context.Context { return parent }, watch: watchsession.NewManager(nil)}
	tool := longTool{started: make(chan struct{}), over: make(chan struct{})}
	h := NewHTTPServer(runtime, "test", mcpx.Policy{}, tool)

	ts := httptest.NewServer(h)
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "shutdown-test", Version: "1"}, nil)

	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: ts.Client()}, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = session.Close() }()
	defer close(tool.over)

	go func() { _, _ = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "long"}) }()

	<-tool.started

	if state := runtime.watch.Gate().Snapshot(); state.Jobs != 1 {
		t.Fatalf("a running call is no job of the runtime: %+v", state)
	}

	runtime.watch.Gate().Stop()
	cancelParent()

	ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
	defer cancel()

	if err := runtime.watch.Gate().Wait(ctx); err != nil {
		t.Fatalf("a call outlives the runtime: %v", err)
	}

	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := session.ListTools(t.Context(), nil); err == nil {
		t.Fatal("MCP accepted request after shutdown")
	}
}
