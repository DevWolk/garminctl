//go:build desktop

package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

func TestReadyReportsStartupOnceThroughExistingScope(t *testing.T) {
	t.Parallel()

	address := &url.URL{Scheme: "http", Host: "127.0.0.1:8787"}
	calls := 0
	a := &App{host: new(fakeWindowHost), backend: &Backend{URL: address, cancel: func() {}}}
	a.report.Ready = func(ctx context.Context, scope Scope) {
		calls++

		got, owned, err := scope.Backend()
		if ctx.Err() != nil || err != nil || got != address.String() || !owned {
			t.Errorf("startup scope=%s owned=%v error=%v context=%v", got, owned, err, ctx.Err())
		}
	}
	a.startup(t.Context())
	a.Ready()
	a.Ready()
	a.operations.close()
	a.Ready()

	if calls != 1 {
		t.Fatalf("startup notices=%d, want one", calls)
	}
}

func TestSecondCopyEndsWithTheCodeTheUpdaterKnows(t *testing.T) {
	t.Parallel()

	if code := singleInstance(new(v3WindowHost)).ExitCode; code != updatetransport.StartupExitAlreadyOpen {
		t.Fatalf("exit code=%d", code)
	}
}

func TestReadyDoesNotNotifyAfterWindowLifetimeEnds(t *testing.T) {
	t.Parallel()

	a := &App{host: new(fakeWindowHost), report: Startup{Ready: func(context.Context, Scope) { t.Error("startup notification escaped the window lifetime") }}}
	a.startup(t.Context())
	a.operations.close()
	a.Ready()
}

// The page that failed to load replaces the application, and the native host
// ends the program after a fatal error; the updater needs the text of both.
func TestStartupReportsPageAndHostErrors(t *testing.T) {
	t.Parallel()

	var failed, trouble []string

	a := &App{host: new(fakeWindowHost), report: Startup{
		Failed:  func(err error) { failed = append(failed, err.Error()) },
		Trouble: func(err error) { trouble = append(trouble, err.Error()) },
	}}

	gone := httptest.NewServer(http.NotFoundHandler())
	target, err := url.Parse(gone.URL)
	gone.Close()

	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+windowsDesktopHost+"/", nil)
	request.Header.Set("Accept", "text/html")
	proxyWithPageFailure(target, nil, a.pageFailed).ServeHTTP(httptest.NewRecorder(), request)

	closed, cancel := context.WithCancel(t.Context())
	cancel()
	proxyWithPageFailure(target, nil, a.pageFailed).ServeHTTP(httptest.NewRecorder(), request.WithContext(closed))

	a.hostFailed(errors.New("unable to initialise WebView2"))

	if len(failed) != 1 || !strings.Contains(failed[0], "refused") || !slices.Equal(trouble, []string{"unable to initialise WebView2"}) {
		t.Fatalf("failed=%q trouble=%q", failed, trouble)
	}
}
