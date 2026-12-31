package mcpx

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	waitTool = "wait"
	waitURI  = "garminctl://wait"
)

// waitTools has a tool and a resource that work until their context ends.
type waitTools struct{ started chan struct{} }

func (w waitTools) ToolProfile() string { return waitTool }

func (w waitTools) wait(ctx context.Context) error {
	w.started <- struct{}{}

	<-ctx.Done()

	return ctx.Err()
}

func (w waitTools) RegisterTools(s *Server) {
	AddTool(s, &mcp.Tool{Name: waitTool, Annotations: ReadOnly("Wait", false)}, func(ctx context.Context, _ sizeIn) (sizeOut, error) {
		return sizeOut{}, w.wait(ctx)
	})
}

func (w waitTools) RegisterResources(s *Server) {
	s.AddResource(&mcp.Resource{URI: waitURI, Name: waitTool}, func(ctx context.Context) (any, error) { return nil, w.wait(ctx) })
}

// A shutdown stops the gate, ends the process and waits for what still runs. A model
// reads why its tool failed; a resource has no such answer.
func TestACallBelongsToTheProcess(t *testing.T) {
	t.Parallel()

	for name, call := range map[string]func(context.Context, *mcp.ClientSession) string{
		"tool": func(ctx context.Context, client *mcp.ClientSession) string {
			result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: waitTool})
			if err != nil || !result.IsError {
				return "no result of a failed tool"
			}

			text, _ := result.Content[0].(*mcp.TextContent)

			return text.Text
		},
		"resource": func(ctx context.Context, client *mcp.ClientSession) string {
			_, err := client.ReadResource(ctx, &mcp.ReadResourceParams{URI: waitURI})
			if err == nil {
				return "no error"
			}

			return err.Error()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				process, end := context.WithCancel(t.Context())
				defer end()

				watch, tools, answer := watchsession.NewManager(nil), waitTools{started: make(chan struct{})}, make(chan string, 1)
				client, gate := connectTo(t, process, watch, Policy{}, tools), watch.Gate()

				go func() { answer <- call(t.Context(), client) }()

				<-tools.started

				if state := gate.Snapshot(); state != (lifecycle.Snapshot{State: lifecycle.Running, Jobs: 1}) {
					t.Fatalf("a running call holds %+v", state)
				}

				ended := time.Now()

				gate.Stop()
				end()

				if err := gate.Wait(t.Context()); err != nil {
					t.Fatal(err)
				}

				if late := time.Since(ended); late != 0 {
					t.Fatalf("the call outlives the process by %v", late)
				}

				if got := <-answer; !strings.HasSuffix(got, context.Canceled.Error()) {
					t.Errorf("a call that the shutdown ended answers %q", got)
				}

				if got := call(t.Context(), client); !strings.HasSuffix(got, lifecycle.ErrStopped.Error()) {
					t.Errorf("a call after the shutdown answers %q", got)
				}
			})
		})
	}
}
