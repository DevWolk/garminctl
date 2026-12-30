// Package web serves the browser UI and the JSON API.
package web

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/httpx"
	"github.com/DevWolk/garminctl/internal/ship/mcpserver"
	"github.com/DevWolk/garminctl/internal/ship/mcpx"
	"github.com/DevWolk/garminctl/internal/ship/notify"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

//go:embed ui
var uiFS embed.FS

// ShutdownTimeout bounds the end of a server and of the runtime it serves.
const ShutdownTimeout = 3 * time.Second

// Features contains adapters assembled by the composition root. HTTP and MCP
// shells receive registrations, never import the feature implementations.
// Functions taking a Session borrow the caller's lease only for that call.
type Features struct {
	// Source names the watch or directory this server reads; /api/server
	// reports it so a desktop window reuses only a server for its own data.
	Source string
	HTTP   []httpx.RouteRegistrar
	MCP    []mcpx.ToolRegistrar
	// MCPPolicy selects the MCP tools; the HTTP API is not affected.
	MCPPolicy mcpx.Policy
	// WatchSummary is the connection-state view of the leased watch.
	WatchSummary func(context.Context, *watchsession.Session) (any, error)
	// WatchModel names the leased watch in notifications.
	WatchModel func(context.Context, *watchsession.Session) (string, error)
	// SoftwareUpdates names the offered watch updates as "product version".
	SoftwareUpdates func(context.Context, *watchsession.Session) ([]string, error)
	// Refresh drops the cached device state of the leased watch.
	Refresh func(*watchsession.Session)
	// AutoSync runs or joins the sync for a newly plugged watch and describes
	// its outcome; without a signed-in account it returns no notes and ok.
	// ok is false when ctx ended before the sync finished.
	AutoSync func(ctx context.Context, epoch watchsession.ConnectionEpoch) (notes []string, ok bool)
}

// Runtime is the process owner this shell serves and closes. The composition
// root supplies it; Stop rejects new work and Close joins it.
type Runtime interface {
	Context() context.Context
	Manager() *watchsession.Manager
	Stop()
	Close(context.Context) error
}

// Server holds the lazily connected device service.
type Server struct {
	features   Features
	manager    *watchsession.Manager
	runtime    Runtime
	watchDone  <-chan struct{}
	auto       autoState
	version    string
	mcp        *mcpserver.HTTPServer
	probeQuiet time.Duration
	watchEvery time.Duration
	notify     func(context.Context, string, string)
}

// statusResponse is the connection state the UI polls.
type statusResponse struct {
	Connected bool `json:"connected"`
	// Connection changes when the watch was opened anew: it can be another watch.
	Connection watchsession.ConnectionEpoch `json:"connection,omitempty"`
	Summary    any                          `json:"summary,omitempty"`
	Auto       map[string]any               `json:"auto,omitempty"`
	Error      string                       `json:"error,omitempty"`
}

// ServeRuntime serves an already-bound listener with owners supplied by the
// composition root. It owns the listener and closes the runtime on every exit.
func ServeRuntime(listener net.Listener, runtime Runtime, autoSync bool, version string, features Features) error {
	ctx, cancel := context.WithCancel(runtime.Context())
	defer cancel()

	s := serverWithRuntime(runtime, autoSync, features)

	s.version = version
	addr := listener.Addr().String()

	h, err := s.handler(addr)
	if err != nil {
		closeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
		defer stop()

		return errors.Join(err, listener.Close(), s.runtime.Close(closeCtx))
	}

	if autoSync {
		done := make(chan struct{})

		s.watchDone = done
		go func() { defer close(done); s.watch(ctx) }()
	}

	// No read or write timeout on purpose: track uploads and syncs run for minutes.
	connections := new(serverConnections)
	srv := &http.Server{
		Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second,
		BaseContext: func(_ net.Listener) context.Context { return ctx },
	}
	connections.attach(srv)

	var shutdownErr error

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)

		<-ctx.Done()

		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
		defer cancel()

		s.runtime.Stop()
		connections.closeUnread()

		if s.watchDone != nil {
			select {
			case <-s.watchDone:
			case <-sctx.Done():
				shutdownErr = errors.Join(shutdownErr, sctx.Err())
			}
		}

		shutdownErr = errors.Join(shutdownErr, s.runtime.Close(sctx))

		if err := srv.Shutdown(sctx); err != nil {
			shutdownErr = errors.Join(shutdownErr, err, srv.Close())
		}

		shutdownErr = errors.Join(shutdownErr, s.mcp.Close(sctx))
	}()

	slog.Info("garminctl web UI listening", "url", "http://"+addr)

	err = srv.Serve(listener)

	cancel()
	<-stopped

	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.Join(err, shutdownErr)
	}

	return shutdownErr
}

func serverWithRuntime(runtime Runtime, autoSync bool, features Features) *Server {
	s := &Server{features: features, manager: runtime.Manager(), runtime: runtime, probeQuiet: watchTick, watchEvery: watchTick, notify: notify.Send}
	s.auto.Enabled = autoSync

	return s
}

// handler builds the routes. addr is the listen address browsers are
// expected to use; requests from other origins are refused.
func (s *Server) handler(addr string) (http.Handler, error) {
	mux := http.NewServeMux()
	s.routes(mux)

	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return nil, err
	}

	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil, err
	}

	native, err := nativeIndex(index)
	if err != nil {
		return nil, err
	}

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(httpx.PageNonceHeader) != "" {
			native.ServeHTTP(w, r)
			return
		}

		http.ServeFileFS(w, r, sub, "index.html")
	}
	files := http.FileServer(http.FS(sub))
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path == "/" || r.URL.Path == "/index.html") && r.Header.Get(httpx.PageNonceHeader) != "" {
			serveIndex(w, r)
			return
		}

		files.ServeHTTP(w, r)
	})
	mux.Handle("/", ui)

	tabs := map[string]bool{}
	for _, m := range uiTab.FindAllSubmatch(index, -1) {
		tabs[string(m[1])] = true
	}

	// The UI keeps the open tab and item in the path (/apps/NAME), so a
	// reload or a pasted link gets index.html; any other path is a file.
	page := func(w http.ResponseWriter, r *http.Request) {
		if !tabs[r.PathValue("tab")] {
			ui.ServeHTTP(w, r)
			return
		}

		serveIndex(w, r)
	}
	mux.HandleFunc("GET /{tab}", page)
	mux.HandleFunc("GET /{tab}/{rest...}", page)

	return logRequests(httpx.LocalOnly(addr, mux)), nil
}

// uiTab finds the tab names index.html declares, so the page routes follow
// the nav without a second list here.
var uiTab = regexp.MustCompile(`data-tab="([a-z]+)"`)

func (s *Server) routes(mux *http.ServeMux) {
	for _, registrar := range s.features.HTTP {
		registrar.RegisterRoutes(mux)
	}

	s.mcp = mcpserver.NewHTTPServer(s.runtime.Context(), s.version, s.features.MCPPolicy, s.features.MCP...)
	mux.Handle("GET /mcp", s.mcp)
	mux.Handle("POST /mcp", s.mcp)
	mux.Handle("DELETE /mcp", s.mcp)
	mux.HandleFunc("GET /api/mcp", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"endpoint": "http://" + r.Host + "/mcp", "status": s.mcp.Snapshot()})
	})
	mux.HandleFunc("GET /api/server", func(w http.ResponseWriter, _ *http.Request) {
		identity := map[string]string{"application": "garminctl", "version": s.version, "desktopAPI": "1"}
		// The update helper of v0.10.0 and older refuses an answer with any other
		// field, and it is the old helper that checks the new version.
		if s.features.Source != "" {
			identity["source"] = s.features.Source
		}

		httpx.WriteJSON(w, http.StatusOK, identity)
	})
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/connect", httpx.Admit(s.manager.Gate(), s.connect))
	mux.HandleFunc("POST /api/disconnect", httpx.Admit(s.manager.Gate(), s.disconnectHandler))
	mux.HandleFunc("POST /api/refresh", httpx.Admit(s.manager.Gate(), s.refresh))
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		h.ServeHTTP(w, r)

		if strings.HasPrefix(r.URL.Path, "/api/") {
			slog.Info("api", "method", r.Method, "uri", r.URL.RequestURI(), "took", time.Since(start).Round(time.Millisecond))
		}
	})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("connect") == "" {
		s.currentStatus(w, r)
		return
	}

	s.openStatus(w, r, s.autoSnapshot())
}

// openStatus serves a request that asks to connect. It first drops a
// connection whose watch is gone, so that the watch is opened as it is now.
// Other operations fail on such a connection instead: they may belong to the
// watch that was there before.
func (s *Server) openStatus(w http.ResponseWriter, r *http.Request, auto map[string]any) {
	_, _ = httpx.WithCurrentWatch(r.Context(), s.manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		if lease == nil {
			return nil, nil
		}

		return lease.Session().Stat(ctx, "GARMIN")
	}) // WithWatch reports what still stands in the way.

	httpx.WithWatch(w, r, s.manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		sum, err := s.features.WatchSummary(ctx, lease.Session())
		if err != nil {
			return nil, err
		}

		return statusResponse{Connected: true, Connection: lease.Epoch(), Summary: sum, Auto: auto}, nil
	})
}

// currentStatus never opens the watch. One that is gone is an answer, not an
// error.
func (s *Server) currentStatus(w http.ResponseWriter, r *http.Request) {
	st := statusResponse{Auto: s.autoSnapshot()}
	if s.manager.Current() == nil {
		httpx.WriteJSON(w, http.StatusOK, st)
		return
	}

	_, err := httpx.WithCurrentWatch(r.Context(), s.manager, func(ctx context.Context, lease *watchsession.Lease) (any, error) {
		if lease == nil {
			return nil, nil
		}

		sum, err := s.features.WatchSummary(ctx, lease.Session())
		if err == nil {
			st.Connected, st.Connection, st.Summary = true, lease.Epoch(), sum
		}

		return nil, err
	})
	if err != nil && !errors.Is(err, device.ErrDisconnected) {
		httpx.WriteJSON(w, httpx.ErrorStatus(err, http.StatusInternalServerError), statusResponse{Error: err.Error()})
		return
	}

	httpx.WriteJSON(w, http.StatusOK, st)
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) { s.openStatus(w, r, nil) }

func (s *Server) disconnectHandler(w http.ResponseWriter, _ *http.Request) {
	s.manager.Drop()
	httpx.WriteJSON(w, http.StatusOK, statusResponse{})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, s.manager, func(_ context.Context, lease *watchsession.Lease) (any, error) {
		s.features.Refresh(lease.Session())
		return map[string]any{"ok": true}, nil
	})
}

// ---------- Garmin Connect ----------

// ---------- Connect IQ store ----------
