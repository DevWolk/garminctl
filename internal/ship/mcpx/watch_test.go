package mcpx

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type boundKey struct{}

// The work of a tool ends with the process, which the context of the binder says.
func TestToolWorkIsBoundToTheProcess(t *testing.T) {
	t.Parallel()

	type tool = mcp.ToolHandlerFor[string, metadataOutput]

	failure := errors.New("synthetic failure")

	for name, bound := range map[string]func(*watchsession.Manager, Binder, func(context.Context)) tool{
		"with the watch": func(manager *watchsession.Manager, bind Binder, work func(context.Context)) tool {
			return WithWatch(manager, bind, func(ctx context.Context, sess *watchsession.Session, in string) (metadataOutput, error) {
				if sess.Epoch() != manager.CurrentEpoch() {
					t.Error("the tool did not get the watch")
				}

				work(ctx)

				return metadataOutput{Reply: in}, failure
			})
		},
		"with the account": func(manager *watchsession.Manager, bind Binder, work func(context.Context)) tool {
			return WithAccount(manager, bind, func(ctx context.Context, in string) (metadataOutput, error) {
				work(ctx)
				return metadataOutput{Reply: in}, failure
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
			t.Cleanup(manager.Drop)

			worked, ended := false, false
			run := bound(manager, func(ctx context.Context) (context.Context, context.CancelFunc) {
				return context.WithValue(ctx, boundKey{}, true), func() { ended = true }
			}, func(ctx context.Context) {
				worked = ctx.Value(boundKey{}) == true && !ended && manager.Gate().Snapshot().Operations == 1
			})

			_, out, err := run(t.Context(), nil, "in")
			if out.Reply != "in" || !errors.Is(err, failure) || !worked || !ended {
				t.Fatalf("answer=%+v error=%v worked=%t ended=%t", out, err, worked, ended)
			}
		})
	}
}
