package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	architectureSettings    = architectureModule + "/internal/containers/settings"
	architectureWorkouts    = architectureModule + "/internal/containers/workouts"
	architectureApps        = architectureModule + "/internal/containers/apps"
	architectureApplication = architectureModule + "/internal/containers/application"
	architectureProcess     = architectureModule + "/internal/app/process"
	architectureGC          = architectureModule + "/internal/ship/gc"
	architectureDI          = architectureModule + "/internal/" + architectureGraph
	architectureTestdump    = architectureModule + "/internal/ship/testdump"
	architectureHostfile    = architectureModule + "/internal/ship/hostfile"
	architectureHostexec    = architectureModule + "/internal/ship/hostexec"

	architectureBuildsAccount = `import "github.com/DevWolk/garminctl/internal/ship/gc"; var _ = gc.New`
)

func TestArchitectureImportRules(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, from, to string
		forbidden      bool
	}{
		{name: "entry point builds app", from: architectureModule + "/cmd/garminctl", to: architectureModule + "/internal/app"},
		{name: "shell cannot import app", from: architectureModule + "/internal/ship/web", to: architectureModule + "/internal/app", forbidden: true},
		{name: "infrastructure cannot import feature", from: architectureModule + "/internal/ship/watchsession", to: architectureSettings, forbidden: true},
		{name: "core cannot import HTTP helper", from: architectureSettings, to: architectureModule + "/internal/ship/httpx", forbidden: true},
		{name: "own UI uses core", from: architectureSettings + "/ui/http", to: architectureSettings},
		{name: "UI cannot import other feature", from: architectureSettings + "/ui/http", to: architectureApps, forbidden: true},
		{name: "provider joins its own adapters", from: architectureSettings + "/provider", to: architectureSettings + "/ui/http"},
		{name: "provider uses the service graph", from: architectureSettings + "/provider", to: architectureDI},
		{name: "provider imports a library", from: architectureSettings + "/provider", to: "github.com/some/library", forbidden: true},
		{name: "provider cannot import the container library", from: architectureSettings + "/provider", to: architectureContainer + "/v2", forbidden: true},
		{name: "app cannot import the container library", from: architectureModule + "/internal/app/container", to: architectureContainer + "/v2", forbidden: true},
		{name: "the service graph wraps the container library", from: architectureDI, to: architectureContainer + "/v2"},
		{name: "provider cannot import other feature", from: architectureSettings + "/provider", to: architectureApps, forbidden: true},
		{name: "core cannot import the service graph", from: architectureSettings, to: architectureDI, forbidden: true},
		{name: "UI cannot import the service graph", from: architectureSettings + "/ui/http", to: architectureDI, forbidden: true},
		{name: "shell cannot import the service graph", from: architectureModule + "/internal/ship/web", to: architectureDI, forbidden: true},
		{name: "app resolves services", from: architectureModule + "/internal/app/cli", to: architectureDI},
		{name: "container registers providers", from: architectureModule + "/internal/app/container", to: architectureSettings + "/provider"},
		{name: "app does not register providers", from: architectureModule + "/internal/app", to: architectureSettings + "/provider", forbidden: true},
		{name: "core cannot import own UI", from: architectureSettings, to: architectureSettings + "/ui/http", forbidden: true},
		{name: "process runtime builds feature owners", from: architectureProcess, to: architectureModule + "/internal/containers/connect"},
		{name: "shell cannot import process runtime", from: architectureModule + "/internal/ship/web", to: architectureProcess, forbidden: true},
		{name: "feature cannot import process runtime", from: architectureSettings, to: architectureProcess, forbidden: true},
		{name: "HTTP clients allowed", from: architectureSettings, to: "net/http"},
		{name: "MCP SDK forbidden in core", from: architectureSettings, to: "github.com/modelcontextprotocol/go-sdk/mcp", forbidden: true},
		{name: "Wails forbidden in core", from: architectureSettings, to: "github.com/wailsapp/wails/v3/pkg/application", forbidden: true},
		{name: "MCP helper allowed", from: architectureModule + "/internal/ship/mcpx", to: "github.com/modelcontextprotocol/go-sdk/mcp"},
		{name: "reviewed HTML parser", from: architectureModule + "/internal/ship/ciqstore", to: "golang.org/x/net/html"},
		{name: "reviewed USB library", from: architectureModule + "/internal/ship/device/mtp", to: "github.com/google/gousb"},
		{name: "unreviewed feature library", from: architectureSettings, to: "example.com/new/library", forbidden: true},
		{name: "application SemVer allowance", from: architectureModule + "/internal/containers/application", to: "golang.org/x/mod/semver"},
		{name: "host inventory registry allowance", from: architectureModule + "/internal/ship/hostinfo", to: architectureRegistry},
		{name: "host inventory registry allowance is exact", from: architectureModule + "/internal/ship/hostinfo", to: architectureWindows, forbidden: true},
		{name: "application cannot import registry", from: architectureModule + "/internal/containers/application", to: architectureRegistry, forbidden: true},
		{name: "application allowance is package specific", from: architectureModule + "/internal/containers/application", to: "golang.org/x/mod/module", forbidden: true},
		{name: "SemVer allowance is feature specific", from: architectureSettings, to: "golang.org/x/mod/semver", forbidden: true},
		{name: "application cannot import Wails updater", from: architectureModule + "/internal/containers/application", to: architectureUpdater, forbidden: true},
		{name: "update transport cannot import application policy", from: architectureModule + "/internal/ship/updatetransport", to: architectureModule + "/internal/containers/application", forbidden: true},
		{name: "update transport cannot import app wiring", from: architectureModule + "/internal/ship/updatetransport", to: architectureModule + "/internal/app", forbidden: true},
		{name: "selected release transport may adapt headless updater", from: architectureModule + "/internal/ship/updatetransport", to: architectureUpdater},
		{name: "installer may wait on Linux parent handle", from: architectureModule + "/internal/ship/updatetransport", to: architectureUnix},
		{name: "installer may wait on Windows parent handle", from: architectureModule + "/internal/ship/updatetransport", to: architectureWindows},
		{name: "installer handle allowance excludes registry", from: architectureModule + "/internal/ship/updatetransport", to: architectureRegistry, forbidden: true},
		{name: "installer handle allowance is package specific", from: architectureModule + "/internal/ship/updatetransport/other", to: architectureUnix, forbidden: true},
		{name: "application policy cannot open native handles", from: architectureModule + "/internal/containers/application", to: architectureWindows, forbidden: true},
		{name: "update transport cannot import native runtime", from: architectureModule + "/internal/ship/updatetransport", to: "github.com/wailsapp/wails/v3/pkg/application", forbidden: true},
		{name: "update transport allowance excludes provider subpackages", from: architectureModule + "/internal/ship/updatetransport", to: "github.com/wailsapp/wails/v3/pkg/updater/providers/github", forbidden: true},
		{name: "updater allowance is transport package specific", from: architectureModule + "/internal/ship/updatetransport/other", to: architectureUpdater, forbidden: true},
		{name: "app wires release transport", from: architectureModule + "/internal/app", to: architectureModule + "/internal/ship/updatetransport"},
		{name: "app wires release policy", from: architectureModule + "/internal/app", to: architectureModule + "/internal/containers/application"},
		{name: "application has no watch feature dependency", from: architectureModule + "/internal/containers/application", to: architectureApps, forbidden: true},
		{name: "shell cannot import feature adapter", from: architectureModule + "/internal/ship/web", to: architectureSettings + "/ui/http", forbidden: true},
		{name: "shell cannot import feature core", from: architectureModule + "/internal/ship/mcpserver", to: architectureApps, forbidden: true},
		{name: "desktop cannot import web shell", from: architectureModule + "/internal/ship/desktop", to: architectureModule + "/internal/ship/web", forbidden: true},
		{name: "desktop cannot import MCP shell", from: architectureModule + "/internal/ship/desktop", to: architectureModule + "/internal/ship/mcpserver", forbidden: true},
		{name: "web mounts MCP shell", from: architectureModule + "/internal/ship/web", to: architectureModule + "/internal/ship/mcpserver"},
		{name: "UI cannot import web shell", from: architectureSettings + "/ui/http", to: architectureModule + "/internal/ship/web", forbidden: true},
		{name: "UI cannot import MCP shell", from: architectureSettings + "/ui/mcp", to: architectureModule + "/internal/ship/mcpserver", forbidden: true},
		{name: "declared feature edge", from: architectureModule + "/internal/containers/workouts", to: architectureModule + "/internal/containers/connect"},
		{name: "undeclared feature edge", from: architectureModule + "/internal/containers/music", to: architectureModule + "/internal/containers/health", forbidden: true},
		{name: "declared edge is one-way", from: architectureApps, to: architectureModule + "/internal/containers/connect", forbidden: true},
		{name: "host files may protect through Windows", from: architectureHostfile, to: architectureWindows},
		{name: "host file allowance excludes registry", from: architectureHostfile, to: architectureRegistry, forbidden: true},
		{name: "console hiding may use Windows", from: architectureHostexec, to: architectureWindows},
		{name: "console hiding allowance excludes registry", from: architectureHostexec, to: architectureRegistry, forbidden: true},
		{name: "application has no watch session", from: architectureApplication, to: architectureModule + "/internal/ship/watchsession", forbidden: true},
		{name: "application has no device", from: architectureApplication, to: architectureModule + "/internal/ship/device", forbidden: true},
		{name: "application UI has no device transport", from: architectureApplication + "/ui/native", to: architectureModule + "/internal/ship/device/wpd", forbidden: true},
		{name: "application has no HTTP adapter", from: architectureApplication + "/ui/http", to: architectureApplication, forbidden: true},
		{name: "application has no MCP adapter", from: architectureApplication + "/ui/mcp", to: architectureApplication, forbidden: true},
		{name: "app cannot mount an application HTTP adapter", from: architectureModule + "/internal/app", to: architectureApplication + "/ui/http", forbidden: true},
		{name: "native application adapter allowed", from: architectureApplication + "/ui/native", to: architectureApplication},
		{name: "web shell has no account client", from: architectureModule + "/internal/ship/web", to: architectureGC, forbidden: true},
		{name: "MCP shell has no account client", from: architectureModule + "/internal/ship/mcpserver", to: architectureGC, forbidden: true},
		{name: "desktop shell has no account client", from: architectureModule + "/internal/ship/desktop", to: architectureGC, forbidden: true},
		{name: "app wires the account client", from: architectureModule + "/internal/app", to: architectureGC},
		{name: "feature cannot import dump fixtures", from: architectureSettings, to: architectureTestdump, forbidden: true},
		{name: "app cannot import dump fixtures", from: architectureModule + "/internal/app/cli", to: architectureTestdump, forbidden: true},
		{name: "dump fixtures build the account client", from: architectureTestdump, to: architectureGC},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if reason := architectureImportViolation(tt.from, tt.to); (reason != "") != tt.forbidden {
				t.Fatalf("%s -> %s reason=%q forbidden=%t", tt.from, tt.to, reason, tt.forbidden)
			}
		})
	}
}

func TestArchitectureTestImportRules(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, from, to string
		forbidden      bool
	}{
		{name: "feature test uses own core", from: architectureSettings + "_test", to: architectureSettings},
		{name: "feature test uses fixtures", from: architectureSettings, to: architectureModule + "/internal/ship/testdump"},
		{name: "feature test cannot import app", from: architectureSettings + "_test", to: architectureModule + "/internal/app", forbidden: true},
		{name: "UI test may use declared feature edge", from: architectureModule + "/internal/containers/updates/ui/cli", to: architectureApps},
		{name: "feature test cannot add feature edge", from: architectureSettings + "/ui/http_test", to: architectureApps, forbidden: true},
		{name: "shell test assembles features", from: architectureModule + "/internal/ship/web", to: architectureSettings + "/ui/http"},
		{name: "shell test builds the process runtime", from: architectureModule + "/internal/ship/web", to: architectureProcess},
		{name: "feature test cannot import process runtime", from: architectureSettings + "_test", to: architectureProcess, forbidden: true},
		{name: "shell test runs the production composition", from: architectureModule + "/internal/ship/desktop", to: architectureModule + "/internal/app"},
		{name: "infrastructure test uses the probe app injects", from: architectureModule + "/internal/ship/updatetransport", to: architectureModule + "/internal/ship/mcpx"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if reason := architectureTestImportViolation(tt.from, tt.to); (reason != "") != tt.forbidden {
				t.Fatalf("%s -> %s reason=%q forbidden=%t", tt.from, tt.to, reason, tt.forbidden)
			}
		})
	}
}

type architectureFixtureImporter map[string]*types.Package

func (imports architectureFixtureImporter) Import(path string) (*types.Package, error) {
	if pkg := imports[path]; pkg != nil {
		return pkg, nil
	}

	return nil, fmt.Errorf("fixture did not load %s", path)
}

func TestArchitectureTypedRules(t *testing.T) {
	t.Parallel()

	imports := architectureFixtureImporter{}
	for _, pkg := range loadArchitecture(t.Context(), t, architectureView{name: "typed fixtures"}, packages.LoadTypes, "context", "net/http",
		architectureProcess, architectureModule+"/internal/ship/watchsession", architectureModule+"/internal/containers/connect", architectureGC,
		architectureSettings, architectureWorkouts, architectureModule+"/internal/ship/httpx", architectureDI) {
		imports[pkg.PkgPath] = pkg.Types
	}

	for _, tt := range []struct {
		name, owner, code string
		forbidden         bool
	}{
		{name: "upstream client and request APIs", code: `import wire "net/http"; var _ = &wire.Client{}; var _ = wire.MethodGet; var _ = wire.NewRequestWithContext`},
		{name: "domain type may be named Server", code: `type Server struct{}; var _ Server`},
		{name: "aliased ResponseWriter", code: `import wire "net/http"; type Writer = wire.ResponseWriter; var _ Writer`, forbidden: true},
		{name: "handler function", code: `import wire "net/http"; var _ wire.HandlerFunc`, forbidden: true},
		{name: "handler interface", code: `import wire "net/http"; var _ wire.Handler`, forbidden: true},
		{name: "mux constructor value", code: `import wire "net/http"; var _ = wire.NewServeMux`, forbidden: true},
		{name: "server struct", code: `import wire "net/http"; var _ = &wire.Server{}`, forbidden: true},
		{name: "serve function value", code: `import wire "net/http"; var _ = wire.ListenAndServe`, forbidden: true},
		{name: "server APIs belong to UI", owner: architectureSettings + "/ui/http", code: `import wire "net/http"; var _ = &wire.Server{}`},
		{name: "runtime factory alias outside app", owner: architectureModule + "/internal/ship/web", code: `import rt "github.com/DevWolk/garminctl/internal/app/process"; var factory = rt.New`, forbidden: true},
		{name: "runtime factory belongs to app", owner: architectureModule + "/internal/app", code: `import rt "github.com/DevWolk/garminctl/internal/app/process"; var factory = rt.New`},
		{name: "watch owner outside app", owner: architectureModule + "/internal/ship/web", code: `import ws "github.com/DevWolk/garminctl/internal/ship/watchsession"; var _ = ws.NewManager`, forbidden: true},
		{name: "process runtime owns watch manager", owner: architectureProcess, code: `import ws "github.com/DevWolk/garminctl/internal/ship/watchsession"; var _ = ws.NewManagerWithGate`},
		{name: "sync coordinator outside app", owner: architectureModule + "/internal/ship/mcpserver", code: `import c "github.com/DevWolk/garminctl/internal/containers/connect"; var _ = c.NewSyncCoordinator`, forbidden: true},
		{name: "account built by feature UI", owner: architectureSettings + "/ui/http", code: architectureBuildsAccount, forbidden: true},
		{name: "entry point does not build account", owner: architectureModule + "/cmd/garminctl", code: architectureBuildsAccount, forbidden: true},
		{name: "app wiring builds account", owner: architectureModule + "/internal/app", code: architectureBuildsAccount},
		{name: "app CLI does not build account", owner: architectureModule + "/internal/app/cli", code: architectureBuildsAccount, forbidden: true},
		{name: "dump fixtures build account", owner: architectureTestdump, code: architectureBuildsAccount},
		{name: "app CLI cannot build process runtime", owner: architectureModule + "/internal/app/cli", code: `import rt "github.com/DevWolk/garminctl/internal/app/process"; var factory = rt.New`, forbidden: true},
		{name: "app wiring cannot build watch manager", owner: architectureModule + "/internal/app", code: `import ws "github.com/DevWolk/garminctl/internal/ship/watchsession"; var _ = ws.NewManagerWithGate`, forbidden: true},
		{name: "app wiring cannot build sync coordinator", owner: architectureModule + "/internal/app", code: `import c "github.com/DevWolk/garminctl/internal/containers/connect"; var _ = c.NewSyncCoordinator`, forbidden: true},
		{name: "adapter runs an action", owner: architectureSettings + "/ui/http", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; func x(a s.Actions) { _, _ = a.ListSnapshots.Run() }`},
		{name: "adapter calls a function of its core", owner: architectureSettings + "/ui/http", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; func x() { _, _ = s.BuildChangeFile(nil, 0, 0, s.Snapshot{}.Created) }`, forbidden: true},
		{name: "adapter holds a function of its core", owner: architectureSettings + "/ui/http", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; var _ = s.Resolve`, forbidden: true},
		{name: "adapter hides the package name", owner: architectureSettings + "/ui/http", code: `import . "github.com/DevWolk/garminctl/internal/containers/settings"; var _ = Resolve`, forbidden: true},
		{name: "adapter calls a store", owner: architectureSettings + "/ui/http", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; func x(store *s.SnapshotStore) { _ = store.AddPlan(s.AppliedPlan{}) }`, forbidden: true},
		{name: "adapter parses its input", owner: architectureSettings + "/ui/cli", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; var _ = s.ParseChangeSpec`},
		{name: "adapter uses the helper of its interface", owner: architectureSettings + "/ui/http", code: `import "github.com/DevWolk/garminctl/internal/ship/httpx"; var _ = httpx.WriteJSON`},
		{name: "adapter borrows the watch", owner: architectureSettings + "/ui/http", code: `import ("context"; ws "github.com/DevWolk/garminctl/internal/ship/watchsession"); func x(m *ws.Manager) { _, _ = m.Use(nil, func(_ context.Context, s *ws.Session) (*ws.Session, error) { return s, nil }) }`},
		{name: "adapter reads a watch file itself", owner: architectureSettings + "/ui/http", code: `import ws "github.com/DevWolk/garminctl/internal/ship/watchsession"; func x(s *ws.Session) { _, _ = s.ReadFile(nil, "") }`, forbidden: true},
		{name: "the watch feature reads files through an action too", owner: architectureModule + "/internal/containers/watch/ui/http", code: `import ws "github.com/DevWolk/garminctl/internal/ship/watchsession"; func x(s *ws.Session) { _, _ = s.ReadFile(nil, "") }`, forbidden: true},
		{name: "adapter calls Connect itself", owner: architectureSettings + "/ui/http", code: `import "github.com/DevWolk/garminctl/internal/ship/gc"; func x(c *gc.Client) { _ = c.LoggedIn() }`, forbidden: true},
		{name: "adapter runs a ready action", owner: architectureWorkouts + "/ui/http", code: `import w "github.com/DevWolk/garminctl/internal/containers/workouts"; func x(a w.Actions) { _, _ = a.FindExercises.Run(w.ExerciseQuery{}) }`},
		{name: "adapter builds a ready action", owner: architectureWorkouts + "/ui/http", code: `import w "github.com/DevWolk/garminctl/internal/containers/workouts"; var _ = w.FindExercisesAction{}`, forbidden: true},
		{name: "adapter builds all actions", owner: architectureWorkouts + "/ui/http", code: `import w "github.com/DevWolk/garminctl/internal/containers/workouts"; var _ = w.New(nil, nil)`, forbidden: true},
		{name: "the core shares functions", code: `import s "github.com/DevWolk/garminctl/internal/containers/settings"; var _ = s.Resolve`},
		{name: "provider registers a function that makes a cloud", owner: architectureSettings + "/provider", code: `import ("github.com/DevWolk/garminctl/internal/ship/di"; c "github.com/DevWolk/garminctl/internal/containers/connect"); func x(r *di.Registry, f c.CloudFor) { di.Value(r, f) }`},
		{name: "provider registers a cloud", owner: architectureSettings + "/provider", code: `import ("github.com/DevWolk/garminctl/internal/ship/di"; c "github.com/DevWolk/garminctl/internal/containers/connect"); func x(r *di.Registry, cloud *c.Cloud) { di.Value(r, cloud) }`, forbidden: true},
		{name: "app registers what holds a session", owner: architectureModule + "/internal/app/container", code: `import ("github.com/DevWolk/garminctl/internal/ship/di"; ws "github.com/DevWolk/garminctl/internal/ship/watchsession"); type held struct{ s *ws.Session }; func x(r *di.Registry, h *held) { di.Value(r, h) }`, forbidden: true},
		{name: "app registers a leased session", owner: architectureModule + "/internal/app/container", code: `import ("github.com/DevWolk/garminctl/internal/ship/di"; ws "github.com/DevWolk/garminctl/internal/ship/watchsession"); func x(r *di.Registry) { di.Provide(r, func(*di.Resolver) (*ws.Session, error) { return nil, nil }) }`, forbidden: true},
		{name: "process runtime builds sync coordinator", owner: architectureProcess, code: `import c "github.com/DevWolk/garminctl/internal/containers/connect"; var _ = c.NewSyncCoordinator`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			owner := tt.owner
			if owner == "" {
				owner = architectureSettings
			}

			_, info, positions := architectureTypeFixture(t, owner, tt.code, imports)

			violations := architectureTypedViolations(owner, info, positions)
			if (len(violations) > 0) != tt.forbidden {
				t.Fatalf("violations=%v forbidden=%t", violations, tt.forbidden)
			}
		})
	}
}

func TestArchitectureActionRules(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, code string
		forbidden  bool
	}{
		{name: "ready actions", code: `type task struct{}; type XAction struct{ t task }; func (XAction) Run() {}; func (XAction) Preview() {}; func (XAction) help() {}; type Actions struct{ X XAction }`},
		{name: "no ready actions", code: `type XAction struct{ T int }; func (XAction) Run() {}`, forbidden: true},
		{name: "second use case", code: `type XAction struct{}; func (*XAction) Run() {}; func (*XAction) Remove() {}; type Actions struct{ X *XAction }`, forbidden: true},
		{name: "visible dependency", code: `type XAction struct{ Store int }; func (XAction) Run() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "no Run", code: `type XAction struct{}; func (XAction) Preview() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "action outside Actions", code: `type XAction struct{}; func (XAction) Run() {}; type YAction struct{}; func (YAction) Run() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "New builds the actions", code: `type XAction struct{}; func (XAction) Run() {}; type Actions struct{ X XAction }; func New() Actions { return Actions{X: XAction{}} }`},
		{name: "action runs another", code: `type XAction struct{}; func (XAction) Run() {}; type YAction struct{}; func (YAction) Run() { XAction{}.Run() }; type Actions struct{ X XAction; Y YAction }`, forbidden: true},
		{name: "action holds another", code: `type XAction struct{}; func (XAction) Run() {}; type YAction struct{ x XAction }; func (YAction) Run() {}; type Actions struct{ X XAction; Y YAction }`, forbidden: true},
		{name: "sub-action of tasks", code: `type ATask struct{}; type BTask struct{}; type ShareSubAction struct{ a ATask; b *BTask }; type XAction struct{ s *ShareSubAction }; func (XAction) Run() {}; type Actions struct{ X XAction }`},
		{name: "sub-action offered to adapters", code: `type ATask struct{}; type ShareSubAction struct{ a ATask }; type XAction struct{ s ShareSubAction }; func (XAction) Run() {}; type Actions struct{ X XAction; S ShareSubAction }`, forbidden: true},
		{name: "sub-action without a task", code: `type ShareSubAction struct{ n int }; type XAction struct{ s ShareSubAction }; func (XAction) Run() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "sub-action holds another", code: `type ATask struct{}; type OneSubAction struct{ a ATask }; type TwoSubAction struct{ a ATask; one OneSubAction }; type XAction struct{ s TwoSubAction }; func (XAction) Run() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "task holds a task", code: `type ATask struct{}; type BTask struct{ a *ATask }; type XAction struct{ b BTask }; func (XAction) Run() {}; type Actions struct{ X XAction }`, forbidden: true},
		{name: "action reaches the others through Actions", code: `type XAction struct{}; func (XAction) Run() {}; type YAction struct{ all *Actions }; func (YAction) Run() {}; type Actions struct{ X XAction; Y YAction }`, forbidden: true},
		{name: "action builds the others", code: `type XAction struct{}; func (XAction) Run() {}; type YAction struct{}; func (YAction) Run() { New().X.Run() }; type Actions struct{ X XAction; Y YAction }; func New() Actions { return Actions{} }`, forbidden: true},
		{name: "something else in Actions", code: `type XAction struct{}; func (XAction) Run() {}; type Store struct{}; type Actions struct{ X XAction; S Store }`, forbidden: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file, _, positions := architectureTypeFixture(t, architectureWorkouts, tt.code, architectureFixtureImporter{})
			info := &types.Info{Uses: map[*ast.Ident]types.Object{}}

			core, err := (&types.Config{}).Check(architectureWorkouts, positions, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}

			violations := slices.Concat(architectureActionViolations(core), architectureLayerViolations(core), architectureSharedActions(core, []*ast.File{file}, info, positions))
			if (len(violations) > 0) != tt.forbidden {
				t.Fatalf("violations=%v forbidden=%t", violations, tt.forbidden)
			}
		})
	}
}

func architectureTypeFixture(t *testing.T, owner, code string, imports types.Importer) (*ast.File, *types.Info, *token.FileSet) {
	t.Helper()

	positions := token.NewFileSet()

	file, err := parser.ParseFile(positions, "fixture.go", "package fixture\n"+code, 0)
	if err != nil {
		t.Fatal(err)
	}

	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}, Instances: map[*ast.Ident]types.Instance{}}

	config := &types.Config{Importer: imports}
	if _, err := config.Check(owner, positions, []*ast.File{file}, info); err != nil {
		t.Fatal(err)
	}

	return file, info, positions
}
