// Package web serves the browser UI and the JSON API. It also follows the plugging in of
// the watch: it runs the sync and the update check that the composition hands it and says
// what came of them.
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

// Options is what the command line decides about a server.
type Options struct {
	// Source names the watch or directory this server reads; /api/server
	// reports it so a desktop window reuses only a server for its own data.
	Source  string
	Version string
	// AutoSync syncs, checks updates and notifies when a watch connects.
	AutoSync bool
	// Policy selects the MCP tools; the HTTP API is not affected.
	Policy mcpx.Policy
}

// Features contains adapters assembled by the composition root. HTTP and MCP
// shells receive registrations, never import the feature implementations.
// Functions taking a Session borrow the caller's lease only for that call.
type Features struct {
	HTTP []httpx.RouteRegistrar
	MCP  []mcpx.ToolRegistrar
	// WatchSummary is the connection-state view of the leased watch.
	WatchSummary func(context.Context, *watchsession.Session) (any, error)
	// WatchModel names the leased watch in notifications. It makes one request, because
	// a busy watch may let each one wait for most of probeTimeout.
	WatchModel func(context.Context, *watchsession.Session) (string, error)
	// SoftwareUpdates names the updates to install on the watch of a connection as
	// "product version".
	SoftwareUpdates func(context.Context, watchsession.ConnectionEpoch) ([]string, error)
	// AutoSync runs or joins the sync for a newly plugged watch and describes its
	// outcome, with no notes when there was nothing to do. Without a signed-in account
	// it says that nothing was synced, which is no failure. failed tells that the sync
	// ended early, or brought nothing because something went wrong.
	AutoSync func(ctx context.Context, epoch watchsession.ConnectionEpoch) (notes []string, failed bool)
}

// Runtime is the process owner this shell serves and closes. The composition
// root supplies it; Stop rejects new work and Close joins it.
type Runtime interface {
	Context() context.Context
	Manager() *watchsession.Manager
	Stop()
	Close(context.Context) error
}

// Server serves the page, the API and the assistant over one watch, and follows its plugging in.
type Server struct {
	options    Options
	features   Features
	manager    *watchsession.Manager
	runtime    Runtime
	watchDone  <-chan struct{}
	auto       autoState
	mcp        *mcpx.HTTPServer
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
func ServeRuntime(listener net.Listener, runtime Runtime, options Options, features Features) error {
	ctx, cancel := context.WithCancel(runtime.Context())
	defer cancel()

	s := serverWithRuntime(runtime, options, features)
	addr := listener.Addr().String()

	h, err := s.handler(addr)
	if err != nil {
		closeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
		defer stop()

		return errors.Join(err, listener.Close(), s.runtime.Close(closeCtx))
	}

	if options.AutoSync {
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

func serverWithRuntime(runtime Runtime, options Options, features Features) *Server {
	s := &Server{options: options, features: features, manager: runtime.Manager(), runtime: runtime, probeQuiet: watchTick, watchEvery: watchTick, notify: notify.Send}
	s.auto.Enabled = options.AutoSync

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

	s.mcp = mcpserver.NewHTTPServer(s.runtime, s.options.Version, s.options.Policy, s.features.MCP...)
	mux.Handle("GET /mcp", s.mcp)
	mux.Handle("POST /mcp", s.mcp)
	mux.Handle("DELETE /mcp", s.mcp)
	mux.HandleFunc("GET /api/mcp", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"endpoint": "http://" + r.Host + "/mcp", "status": s.mcp.Snapshot()})
	})
	mux.HandleFunc("GET /api/server", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{
			"application": "garminctl", "version": s.options.Version, "source": s.options.Source,
			"desktopAPI": httpx.DesktopAPI,
		})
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
	s.manager.Allow()

	_, _ = s.manager.UseCurrent(r.Context(), func(ctx context.Context, sess *watchsession.Session) (device.Entry, error) {
		if sess == nil {
			return device.Entry{}, nil
		}

		return sess.Stat(ctx, "GARMIN")
	}) // WithWatch reports what still stands in the way.

	httpx.WithWatch(w, r, s.manager, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		sum, err := s.features.WatchSummary(ctx, sess)
		if err != nil {
			return nil, err
		}

		return statusResponse{Connected: true, Connection: sess.Epoch(), Summary: sum, Auto: auto}, nil
	})
}

// currentStatus never opens the watch. One that is gone is an answer, not an
// error.
func (s *Server) currentStatus(w http.ResponseWriter, r *http.Request) {
	st := statusResponse{Auto: s.autoSnapshot()}
	if s.manager.CurrentEpoch() == 0 {
		httpx.WriteJSON(w, http.StatusOK, st)
		return
	}

	_, err := s.manager.UseCurrent(r.Context(), func(ctx context.Context, sess *watchsession.Session) (any, error) {
		if sess == nil {
			return nil, nil
		}

		sum, err := s.features.WatchSummary(ctx, sess)
		if err == nil {
			st.Connected, st.Connection, st.Summary = true, sess.Epoch(), sum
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
	s.manager.LetGo()
	httpx.WriteJSON(w, http.StatusOK, statusResponse{})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	httpx.WithWatch(w, r, s.manager, func(_ context.Context, sess *watchsession.Session) (any, error) {
		sess.Refresh()
		return map[string]any{"ok": true}, nil
	})
}
