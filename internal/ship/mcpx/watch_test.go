package mcpx

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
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

func TestResourceWorkIsBoundToTheProcess(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic failure")

	for name, bound := range map[string]func(*watchsession.Manager, Binder, func(context.Context) (any, error)) mcp.ResourceHandler{
		"with the watch": func(manager *watchsession.Manager, bind Binder, work func(context.Context) (any, error)) mcp.ResourceHandler {
			return ResourceWithWatch(manager, bind, func(ctx context.Context, sess *watchsession.Session) (any, error) {
				if sess.Epoch() != manager.CurrentEpoch() {
					t.Error("the resource did not get the watch")
				}

				return work(ctx)
			})
		},
		"with the account": func(manager *watchsession.Manager, bind Binder, work func(context.Context) (any, error)) mcp.ResourceHandler {
			return ResourceWithAccount(manager, bind, work)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
			t.Cleanup(manager.Drop)

			ended := false
			bind := func(ctx context.Context) (context.Context, context.CancelFunc) {
				return context.WithValue(ctx, boundKey{}, true), func() { ended = true }
			}
			read := func(work func(context.Context) (any, error)) (*mcp.ReadResourceResult, error) {
				return bound(manager, bind, work)(t.Context(), &mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: "garminctl://x"}})
			}

			result, err := read(func(ctx context.Context) (any, error) {
				return []any{ctx.Value(boundKey{}), ended, manager.Gate().Snapshot().Operations}, nil
			})
			if err != nil || result.Contents[0].Text != "[\n  true,\n  false,\n  1\n]" || !ended {
				t.Fatalf("answer=%+v error=%v ended=%t", result, err, ended)
			}

			if _, err := read(func(context.Context) (any, error) { return nil, failure }); !errors.Is(err, failure) {
				t.Fatalf("error=%v", err)
			}

			manager.Gate().Stop()

			if _, err := read(func(context.Context) (any, error) { return "started", nil }); !errors.Is(err, lifecycle.ErrStopped) {
				t.Fatalf("while stopping: %v", err)
			}
		})
	}
}
