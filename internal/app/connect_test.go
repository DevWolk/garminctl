package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestCloudsOfAProcessDeliverAQueuedMessageOnce(t *testing.T) {
	t.Parallel()

	root := testdump.ConnectRoot(t)
	watch := NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, testHost(t))

	t.Cleanup(func() {
		if err := watch.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})

	// The fake Connect lists the message as new on every request, as a listing
	// taken before another pull's acknowledgement would.
	services := testServices(t, watch, testdump.ConnectClient(t, ""))

	epoch, err := watch.Manager().Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	actions := resolve[connect.Actions](t, services)

	for i := range 2 {
		job, err := actions.JoinSync.Run(t.Context(), connect.SyncOptions{Download: true, Epoch: epoch})
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}

		<-job.Done()

		if state := actions.SyncState.Run(); state.Error != "" || len(state.Result.Errors) > 0 {
			t.Fatalf("sync %d: %s %q", i, state.Error, state.Result.Errors)
		}
	}

	written, err := os.ReadDir(filepath.Join(root, "GARMIN", "NewFiles"))
	if err != nil {
		t.Fatal(err)
	}

	if len(written) != 1 {
		t.Fatalf("queued message written %d times", len(written))
	}
}

// testServices builds the features over runtime and the given account.
func testServices(t *testing.T, runtime *process.Runtime, account *gc.Client) *di.Container {
	t.Helper()

	host := testHost(t)
	host.Account = func() *gc.Client { return account }

	services, err := container.NewServer(runtime, host)
	if err != nil {
		t.Fatal(err)
	}

	return services
}

func resolve[T any](t *testing.T, services *di.Container) T {
	t.Helper()

	service, err := di.Get[T](services)
	if err != nil {
		t.Fatal(err)
	}

	return service
}

// Everything a program keeps lies in the folders of its user.
func TestThisComputerUsesTheFoldersOfTheUser(t *testing.T) { //nolint:paralleltest // names the folders of the user
	cache, config := t.TempDir(), t.TempDir()
	for name, folder := range map[string]string{"XDG_CACHE_HOME": cache, "LOCALAPPDATA": cache, "XDG_CONFIG_HOME": config, "APPDATA": config} {
		t.Setenv(name, folder)
	}

	host := ThisComputer()
	if want := filepath.Join(cache, "garminctl"); host.Cache != want || host.Transport != (named{http.DefaultTransport}) {
		t.Fatalf("host=%+v, want the cache %s", host, want)
	}

	account := filepath.Join(config, "garminctl", "garmin-connect.json")
	if err := os.MkdirAll(filepath.Dir(account), 0o700); err != nil {
		t.Fatal(err)
	}

	testdump.SaveAccount(t, account)

	if !host.Account().LoggedIn() {
		t.Fatalf("the account saved in %s is not used", account)
	}
}

func TestARuntimeKeepsActivitiesInTheCacheOfItsHost(t *testing.T) {
	t.Parallel()

	root, host := testdump.HealthRoot(t), testHost(t)
	runtime := NewRuntime(t.Context(), func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, host)

	_, err := runtime.Activities.Activities(t.Context(), true)
	if err := errors.Join(err, runtime.Close(context.WithoutCancel(t.Context()))); err != nil {
		t.Fatal(err)
	}

	if files, err := filepath.Glob(filepath.Join(host.Cache, "activities-*.json")); err != nil || len(files) != 1 {
		t.Fatalf("activities kept in the cache: %q, %v", files, err)
	}
}

// testHost is a computer of its own for one test: nobody is signed in and no service
// answers.
func testHost(t *testing.T) container.Host {
	t.Helper()

	return container.Host{
		Account:   func() *gc.Client { return gc.New(filepath.Join(t.TempDir(), "account.json")) },
		Cache:     t.TempDir(),
		Transport: testdump.Offline{},
	}
}

func TestEveryRequestNamesTheProgram(t *testing.T) {
	t.Parallel()

	var agent string

	service := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { agent = r.UserAgent() }))
	t.Cleanup(service.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, service.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ThisComputer().Transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil || agent != "garminctl" || len(req.Header) != 0 {
		t.Fatalf("the service heard from %q, the request has %v, %v", agent, req.Header, err)
	}
}
