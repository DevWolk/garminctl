package app

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/updates"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// A feature whose provider is missing from the container would disappear from
// the servers without an error.
func TestServerOffersEveryFeature(t *testing.T) {
	t.Parallel()

	runtime := NewRuntime(t.Context(), nil, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	features, err := webFeatures(runtime, testHost(t))
	if err != nil {
		t.Fatal(err)
	}

	var routes, tools []string
	for _, adapter := range features.HTTP {
		routes = append(routes, adapterFeature(adapter))
	}

	for _, adapter := range features.MCP {
		tools = append(tools, adapterFeature(adapter))
	}

	slices.Sort(routes)
	slices.Sort(tools)

	if !slices.Equal(routes, ToolProfiles) || !slices.Equal(tools, ToolProfiles) {
		t.Fatalf("HTTP=%v MCP=%v, want %v", routes, tools, ToolProfiles)
	}
}

// The web shell calls these without asking which of them are set.
func TestServerGivesTheWebShellItsCallbacks(t *testing.T) {
	t.Parallel()

	root := testdump.ConnectRoot(t)
	runtime := NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	host := testHost(t)
	host.Account = func() *gc.Client { return testdump.ConnectClient(t, "") }

	features, err := webFeatures(runtime, host)
	if err != nil {
		t.Fatal(err)
	}

	if features.WatchSummary == nil || features.WatchModel == nil || features.SoftwareUpdates == nil {
		t.Fatalf("features=%+v", features)
	}

	epoch, err := runtime.Manager().Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if notes, failed := features.AutoSync(t.Context(), epoch); failed || len(notes) != 2 {
		t.Fatalf("notes=%q failed=%t", notes, failed)
	}
}

// countedWatch counts what it is asked for.
type countedWatch struct {
	device.Device
	requests int
}

func (w *countedWatch) List(ctx context.Context, path string) ([]device.Entry, error) {
	w.requests++
	return w.Device.List(ctx, path)
}

func (w *countedWatch) Stat(ctx context.Context, path string) (device.Entry, error) {
	w.requests++
	return w.Device.Stat(ctx, path)
}

func (w *countedWatch) Read(ctx context.Context, path string) ([]byte, error) {
	w.requests++
	return w.Device.Read(ctx, path)
}

func TestTheModelOfTheWatchTakesOneRequest(t *testing.T) {
	t.Parallel()

	files, err := device.NewDirFS(testdump.ConnectRoot(t))
	if err != nil {
		t.Fatal(err)
	}

	watch := &countedWatch{Device: files}
	runtime := NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return watch, nil }, testHost(t))
	t.Cleanup(func() { _ = runtime.Close(context.WithoutCancel(t.Context())) })

	features, err := webFeatures(runtime, testHost(t))
	if err != nil {
		t.Fatal(err)
	}

	model, err := runtime.Manager().Use(t.Context(), features.WatchModel)
	if err != nil || model != "Fixture watch" || watch.requests != 1 {
		t.Fatalf("model %q, %v after %d requests", model, err, watch.requests)
	}
}

// One of the two updates that Garmin offers here is installed already.
func TestTheShellIsToldOfUpdatesToInstall(t *testing.T) {
	t.Parallel()

	garmin := testdump.UpdateTransport("")
	root := testdump.UpdateRoot(t)
	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	t.Cleanup(watch.Drop)

	epoch, err := watch.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	name := softwareUpdateNames(updates.New(garmin, ciqstore.New(garmin, t.TempDir()), watch, nil))

	names, err := name(t.Context(), epoch)
	if want := []string{"Fixture firmware 2.00"}; err != nil || !slices.Equal(names, want) {
		t.Fatalf("names = %q, %v, want %q", names, err, want)
	}

	staged := filepath.Join(root, "Garmin", "RemoteSW")
	if err := errors.Join(os.MkdirAll(staged, 0o700), os.WriteFile(filepath.Join(staged, "GUPDATE.GCD"), []byte(testdump.UpdatePayload), 0o600)); err != nil {
		t.Fatal(err)
	}

	if names, err := name(t.Context(), epoch); err != nil || names != nil {
		t.Fatalf("names with the file on the watch = %q, %v", names, err)
	}
}

// adapterFeature names the feature an adapter's package belongs to.
func adapterFeature(adapter any) string {
	_, name, _ := strings.Cut(reflect.TypeOf(adapter).Elem().PkgPath(), "/containers/")
	name, _, _ = strings.Cut(name, "/")

	return name
}

// The caller hands over its listener and runtime; both end when the features
// cannot be built.
func TestServersCloseWhatTheyWereGivenWhenTheGraphIsBroken(t *testing.T) {
	t.Parallel()

	broken := testHost(t)
	broken.Transport = nil

	assertEnded := func(t *testing.T, runtime *process.Runtime, err error) {
		t.Helper()

		if err == nil || !strings.Contains(err.Error(), "RoundTripper is nil") {
			t.Fatalf("broken graph=%v", err)
		}

		if state := runtime.Manager().Gate().Snapshot().State; state != lifecycle.Closed {
			t.Fatalf("runtime state=%v", state)
		}
	}

	t.Run("web", func(t *testing.T) {
		t.Parallel()

		var config net.ListenConfig

		listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}

		runtime := NewRuntime(t.Context(), nil, testHost(t))
		assertEnded(t, runtime, Server{Host: broken}.serve(listener, runtime))

		if _, err := listener.Accept(); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("listener=%v", err)
		}
	})

	t.Run("stdio", func(t *testing.T) {
		t.Parallel()

		transport, _ := mcp.NewInMemoryTransports()
		runtime := NewRuntime(t.Context(), nil, testHost(t))
		assertEnded(t, runtime, Server{Host: broken}.serveMCP(runtime, transport))
	})
}
