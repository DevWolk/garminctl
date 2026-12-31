package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/app/container"
	"github.com/DevWolk/garminctl/internal/app/process"
	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/containers/settings"
	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/di"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type closeTrackedDevice struct {
	device.Device
	closes *int
	stat   error
}

func (d closeTrackedDevice) Stat(context.Context, string) (device.Entry, error) {
	return device.Entry{}, d.stat
}

func (d closeTrackedDevice) Close() error {
	*d.closes++
	return d.Device.Close()
}

func TestWithServiceDropsOnlyDisconnectedSessions(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		err    error
		status int
		body   string
		drop   bool
	}{
		{name: "disconnected", err: device.ErrDisconnected, status: http.StatusServiceUnavailable, body: "\"connected\": false,\n \"error\": \"watch disconnected\"", drop: true},
		{name: "busy", err: device.ErrBusy, status: http.StatusConflict, body: `"error": "watch is busy"`},
		{name: "missing", err: device.ErrNotFound, status: http.StatusNotFound, body: `"error": "not found"`},
		{name: "validation", err: device.ErrInvalidArgument, status: http.StatusBadRequest, body: `"error": "invalid device argument"`},
		{name: "cancelled before I/O", err: context.Canceled, status: http.StatusRequestTimeout, body: `"error": "context canceled"`},
		{name: "in-flight deadline", err: errors.Join(device.ErrDisconnected, context.DeadlineExceeded), status: http.StatusGatewayTimeout, body: "\"connected\": false,\n \"error\": \"watch disconnected\\ncontext deadline exceeded\"", drop: true},
		{name: "domain error mentioning bridge", err: errors.New("invalid bridge label"), status: http.StatusInternalServerError, body: `"error": "invalid bridge label"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			opens, closes := 0, 0
			manager := watchsession.NewManager(func(context.Context) (device.Device, error) {
				opens++

				d, err := device.NewDirFS(root)

				return closeTrackedDevice{Device: d, closes: &closes, stat: tt.err}, err
			})
			t.Cleanup(manager.Drop)

			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/files", nil)
			httpx.WithWatch(w, r, manager, func(ctx context.Context, sess *watchsession.Session) (any, error) { return sess.Stat(ctx, "GARMIN") })

			if w.Code != tt.status || w.Body.String() != "{\n "+tt.body+"\n}\n" || (closes == 1) != tt.drop {
				t.Fatalf("response status=%d, closes=%d, body=%s", w.Code, closes, w.Body)
			}

			if _, err := manager.Connect(t.Context()); err != nil {
				t.Fatal(err)
			}

			wantOpens := 1
			if tt.drop {
				wantOpens = 2
			}

			if opens != wantOpens {
				t.Fatalf("connection opens=%d, want=%d", opens, wantOpens)
			}
		})
	}
}

const (
	originHeader    = "Origin"
	fetchSiteHeader = "Sec-Fetch-Site"
	fetchModeHeader = "Sec-Fetch-Mode"
	crossSite       = "cross-site"
	loopback        = "127.0.0.1"
)

// newTestServer serves the API over a dump of a watch built from the
// garmin package's fixtures. It returns the server and the dump root.
func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	_, ts, root := newTestBackend(t, nil)

	return ts, root
}

// newServer builds a backend from the production container. account is a
// fixture's client, or nil for a signed-out one of the test's own.
func newServer(t *testing.T, open watchsession.Opener, account *gc.Client) *Server {
	t.Helper()

	if account == nil {
		account = gc.New(filepath.Join(t.TempDir(), "garmin-connect.json"))
	}

	runtime := process.New(t.Context(), open)

	services, err := container.NewServer(runtime, container.Host{
		Account: func() *gc.Client { return account },
		// The settings adapters record what they apply; keep that out of the user's cache.
		Snapshots:    &settings.SnapshotStore{Dir: t.TempDir()},
		ForgetCopies: func(context.Context) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	routes, routesErr := di.All[httpx.RouteRegistrar](services)
	tools, toolsErr := di.All[mcpx.ToolRegistrar](services)
	actions, actionsErr := di.Get[watch.Actions](services)

	if err := errors.Join(routesErr, toolsErr, actionsErr); err != nil {
		t.Fatal(err)
	}

	return serverWithRuntime(runtime, false, Features{
		HTTP:    routes,
		MCP:     tools,
		Refresh: func(sess *watchsession.Session) { runtime.AppSchemaCacheFor(sess).Reset(sess.Refresh()) },
		WatchSummary: func(ctx context.Context, sess *watchsession.Session) (any, error) {
			return actions.Summary.Run(ctx, sess)
		},
	})
}

// syncCoordinator is the test backend's shared sync coordinator.
func syncCoordinator(t *testing.T, s *Server) *connect.SyncCoordinator {
	t.Helper()

	runtime, ok := s.runtime.(*process.Runtime)
	if !ok {
		t.Fatalf("test backend runtime is %T", s.runtime)
	}

	return runtime.Sync
}

func newTestBackend(t *testing.T, cloud *gc.Client) (*Server, *httptest.Server, string) {
	t.Helper()

	root := testdump.Root(t)

	s := newServer(t, func(context.Context) (device.Device, error) { return device.NewDirFS(root) }, cloud)

	return s, serveTest(t, s), root
}

func serveTest(t *testing.T, s *Server) *httptest.Server {
	t.Helper()

	ts := httptest.NewUnstartedServer(nil)

	h, err := s.handler(ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	ts.Config.Handler = h
	ts.Config.BaseContext = func(net.Listener) context.Context { return s.runtime.Context() }
	ts.Start()

	t.Cleanup(func() {
		s.runtime.Stop()
		ts.Close()

		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
		defer cancel()

		if err := errors.Join(s.runtime.Close(ctx), s.mcp.Close(ctx)); err != nil {
			t.Error(err)
		}
	})

	return ts
}

func getJSON(t *testing.T, ts *httptest.Server, path string, v any) int {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}

	return resp.StatusCode
}

func TestServer_StatusBeforeConnecting(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	var st statusResponse
	if code := getJSON(t, ts, "/api/status", &st); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}

	if st.Connected || st.Summary != nil || st.Auto["enabled"] != false {
		t.Fatalf("unexpected status before connecting: %+v", st)
	}
}

func TestServer_FilesConnectOnDemand(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	var entries []device.Entry
	if code := getJSON(t, ts, "/api/files?path=GARMIN", &entries); code != http.StatusOK {
		t.Fatalf("files = %d", code)
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name)
	}

	if !strings.Contains(strings.Join(names, ","), "GarminDevice.xml") {
		t.Fatalf("GARMIN listing = %v", names)
	}

	var st statusResponse
	if code := getJSON(t, ts, "/api/status", &st); code != http.StatusOK || !st.Connected || st.Summary == nil {
		t.Fatalf("after a file listing the device should be connected: %d %+v", code, st)
	}

	if code := getJSON(t, ts, "/api/file?path=GARMIN/missing.fit", nil); code != http.StatusNotFound {
		t.Fatalf("missing file = %d, want 404", code)
	}
}

func TestServer_FileDownload(t *testing.T) {
	t.Parallel()

	ts, root := newTestServer(t)

	want, err := os.ReadFile(filepath.Join(root, "GARMIN", "GarminDevice.xml"))
	if err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+"/api/file?path=garmin/garmindevice.xml", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(got) != string(want) {
		t.Fatalf("download: %d, %d bytes (want %d)", resp.StatusCode, len(got), len(want))
	}

	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="garmindevice.xml"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}

	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nosniff header missing")
	}
}

func TestServer_RefusesOtherOrigins(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)
	own := ts.Listener.Addr().String()

	tests := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		host    string
		want    int
	}{
		{name: "no browser headers", want: http.StatusOK},
		{name: "same origin", headers: map[string]string{originHeader: "http://" + own, fetchSiteHeader: "same-origin"}, want: http.StatusOK},
		{name: "localhost host", host: "localhost:" + own[strings.LastIndex(own, ":")+1:], want: http.StatusOK},
		{name: "foreign origin", headers: map[string]string{originHeader: "http://evil.example"}, want: http.StatusForbidden},
		{name: "cross-site fetch", headers: map[string]string{fetchSiteHeader: crossSite, fetchModeHeader: "cors"}, want: http.StatusForbidden},
		{name: "link from another site into the UI", path: "/", headers: map[string]string{fetchSiteHeader: crossSite, fetchModeHeader: "navigate", "Sec-Fetch-Dest": "document"}, want: http.StatusOK},
		{name: "link from another site into the API", headers: map[string]string{fetchSiteHeader: crossSite, fetchModeHeader: "navigate", "Sec-Fetch-Dest": "document"}, want: http.StatusForbidden},
		{name: "cross-site form post", method: http.MethodPost, headers: map[string]string{fetchSiteHeader: crossSite, fetchModeHeader: "navigate", originHeader: "http://evil.example"}, want: http.StatusForbidden},
		{name: "null origin post", method: http.MethodPost, headers: map[string]string{originHeader: "null"}, want: http.StatusForbidden},
		{name: "rebound host", host: "evil.example:8787", want: http.StatusForbidden},
		{name: "wrong port", host: loopback + ":1", want: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			method := tt.method
			if method == "" {
				method = http.MethodGet
			}

			path := tt.path
			if path == "" {
				path = "/api/cloud/sync"
			}

			req, err := http.NewRequestWithContext(context.Background(), method, ts.URL+path, nil)
			if err != nil {
				t.Fatal(err)
			}

			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}

			if tt.host != "" {
				req.Host = tt.host
			}

			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}

			defer resp.Body.Close()

			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

func TestServer_NotFrameable(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}

	if got := resp.Header.Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
		t.Fatalf("Content-Security-Policy = %q", got)
	}
}

func TestServer_UploadTooLargeIsRefused(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	body := bytes.NewReader(make([]byte, httpx.MaxUploadBytes+1))

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL+"/api/file?path=GARMIN/NewFiles/big.bin", body)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload: status = %d, want 413", resp.StatusCode)
	}
}

func TestServer_SyncRejectsMalformedBody(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL+"/api/cloud/sync", strings.NewReader("{not json"))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed sync body: status = %d, want 400", resp.StatusCode)
	}
}

func TestServer_UIRoutes(t *testing.T) {
	t.Parallel()

	ts, _ := newTestServer(t)

	for _, tc := range []struct {
		path string
		want int
		page bool
	}{
		{"/", http.StatusOK, true},
		{"/apps/FACE+", http.StatusOK, true},
		{"/files/GARMIN/Settings", http.StatusOK, true},
		{"/files/GARMIN/Activity/run.fit?view=decode", http.StatusOK, true},
		{"/store?q=solar", http.StatusOK, true},
		{"/app.js", http.StatusOK, false},
		{"/vendor/fonts.css", http.StatusOK, false},
		{"/vendor/fonts/Manrope.ttf", http.StatusOK, false},
		{"/vendor/fonts/JetBrainsMono.ttf", http.StatusOK, false},
		{"/vendor/leaflet/leaflet.css", http.StatusOK, false},
		{"/vendor/leaflet/leaflet.js", http.StatusOK, false},
		{"/vendor/leaflet/images/layers.png", http.StatusOK, false},
		{"/vendor/leaflet/images/layers-2x.png", http.StatusOK, false},
		{"/vendor/leaflet/images/marker-icon.png", http.StatusOK, false},
		{"/vendor/leaflet/images/marker-icon-2x.png", http.StatusOK, false},
		{"/vendor/leaflet/images/marker-shadow.png", http.StatusOK, false},
		{"/nope/FACE+", http.StatusNotFound, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()

			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}

			defer resp.Body.Close()

			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.want {
				t.Fatalf("status %d, want %d", resp.StatusCode, tc.want)
			}

			if got := strings.Contains(string(body), "<title>garminctl"); got != tc.page {
				t.Fatalf("serves the page: %v, want %v", got, tc.page)
			}
		})
	}

	t.Run("manifest", func(t *testing.T) {
		t.Parallel()
		testUIManifest(t, ts)
	})
}

func testUIManifest(t *testing.T, ts *httptest.Server) {
	t.Helper()

	body := getUIAsset(t, ts, "/manifest.json", "application/json")

	var manifest struct {
		ID            string `json:"id"`
		StartURL      string `json:"start_url"`
		Scope         string `json:"scope"`
		Display       string `json:"display"`
		LaunchHandler struct {
			ClientMode string `json:"client_mode"`
		} `json:"launch_handler"`
		Icons []struct {
			Src  string `json:"src"`
			Type string `json:"type"`
		} `json:"icons"`
	}

	if err := json.Unmarshal(body, &manifest); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		got  string
		want string
	}{
		{"id", manifest.ID, "/"},
		{"start_url", manifest.StartURL, "/"},
		{"scope", manifest.Scope, "/"},
		{"display", manifest.Display, "minimal-ui"},
		{"launch_handler", manifest.LaunchHandler.ClientMode, "focus-existing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.got != tc.want {
				t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
			}
		})
	}

	if len(manifest.Icons) == 0 {
		t.Fatal("manifest has no icons")
	}

	for _, icon := range manifest.Icons {
		t.Run(icon.Src, func(t *testing.T) {
			t.Parallel()
			getUIAsset(t, ts, icon.Src, icon.Type)
		})
	}
}

func getUIAsset(t *testing.T, ts *httptest.Server, path, contentType string) []byte {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d, want %d", path, resp.StatusCode, http.StatusOK)
	}

	if got := resp.Header.Get("Content-Type"); got != contentType {
		t.Errorf("%s: Content-Type = %q, want %q", path, got, contentType)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return body
}

// unpluggedDevice answers like a watch until gone is set.
type unpluggedDevice struct {
	device.Device
	gone *atomic.Bool
}

func (d unpluggedDevice) lost() error {
	if d.gone.Load() {
		return fmt.Errorf("%w: unplugged", device.ErrDisconnected)
	}

	return nil
}

func (d unpluggedDevice) List(ctx context.Context, p string) ([]device.Entry, error) {
	if err := d.lost(); err != nil {
		return nil, err
	}

	return d.Device.List(ctx, p)
}

func (d unpluggedDevice) Read(ctx context.Context, p string) ([]byte, error) {
	if err := d.lost(); err != nil {
		return nil, err
	}

	return d.Device.Read(ctx, p)
}

func (d unpluggedDevice) Stat(ctx context.Context, p string) (device.Entry, error) {
	if err := d.lost(); err != nil {
		return device.Entry{}, err
	}

	return d.Device.Stat(ctx, p)
}

// unpluggedServer opens the same dump for every connection. opened holds a
// switch per connection that unplugs its watch.
func unpluggedServer(t *testing.T) (ts *httptest.Server, opened *[]*atomic.Bool) {
	t.Helper()

	root := testdump.Root(t)
	opened = new([]*atomic.Bool)

	return serveTest(t, newServer(t, func(context.Context) (device.Device, error) {
		d, err := device.NewDirFS(root)
		gone := new(atomic.Bool)
		*opened = append(*opened, gone)

		return unpluggedDevice{Device: d, gone: gone}, err
	}, nil)), opened
}

// Without automatic sync nothing else looks for the watch, so the status has to
// notice that it is gone, although the files it reads are in the cache.
func TestServer_StatusNoticesAnUnpluggedWatch(t *testing.T) {
	t.Parallel()

	ts, opened := unpluggedServer(t)

	var before, now statusResponse

	if code := getJSON(t, ts, "/api/status?connect=1", nil); code != http.StatusOK {
		t.Fatalf("connect = %d", code)
	}

	if code := getJSON(t, ts, "/api/status", &before); code != http.StatusOK || !before.Connected || before.Connection == 0 {
		t.Fatalf("connected watch: %d %+v", code, before)
	}

	(*opened)[0].Store(true)

	if code := getJSON(t, ts, "/api/status", &now); code != http.StatusOK || now.Connected || now.Connection != 0 || now.Summary != nil || now.Auto == nil || len(*opened) != 1 {
		t.Fatalf("unplugged watch: %d %+v, connections opened: %d", code, now, len(*opened))
	}

	// The status retired the dead connection, so the next request opens the watch.
	if code := getJSON(t, ts, "/api/navigation", nil); code != http.StatusOK || len(*opened) != 2 {
		t.Fatalf("first request after plugging in again = %d, connections opened: %d", code, len(*opened))
	}
}

func TestServer_ConnectReplacesADeadConnection(t *testing.T) {
	t.Parallel()

	for _, request := range []struct{ method, path string }{
		{http.MethodPost, "/api/connect"},
		{http.MethodGet, "/api/status?connect=1"},
	} {
		t.Run(request.path, func(t *testing.T) {
			t.Parallel()

			ts, opened := unpluggedServer(t)

			connect := func() statusResponse {
				t.Helper()

				req, err := http.NewRequestWithContext(t.Context(), request.method, ts.URL+request.path, nil)
				if err != nil {
					t.Fatal(err)
				}

				resp, err := ts.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()

				var st statusResponse
				if err := json.NewDecoder(resp.Body).Decode(&st); err != nil || resp.StatusCode != http.StatusOK || !st.Connected {
					t.Fatalf("status=%d %+v error=%v", resp.StatusCode, st, err)
				}

				return st
			}

			first, again := connect(), connect()
			if len(*opened) != 1 || again.Connection != first.Connection {
				t.Fatalf("a live connection was replaced: %d, then %d", first.Connection, again.Connection)
			}

			(*opened)[0].Store(true)

			if replaced := connect(); len(*opened) != 2 || replaced.Connection == first.Connection {
				t.Fatalf("connection %d after %d, connections opened: %d", replaced.Connection, first.Connection, len(*opened))
			}
		})
	}
}

// Another watch may be plugged in by now, so an operation prepared for the one
// that is gone must not reach it.
func TestServer_OperationDoesNotReplaceADeadConnection(t *testing.T) {
	t.Parallel()

	ts, opened := unpluggedServer(t)
	if code := getJSON(t, ts, "/api/status?connect=1", nil); code != http.StatusOK {
		t.Fatalf("connect = %d", code)
	}

	(*opened)[0].Store(true)

	if code := getJSON(t, ts, "/api/files?path=GARMIN", nil); code != http.StatusServiceUnavailable || len(*opened) != 1 {
		t.Fatalf("files = %d, connections opened: %d", code, len(*opened))
	}
}
