package architecture

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"
)

const (
	architectureModule      = "github.com/DevWolk/garminctl"
	architectureCGODisabled = "CGO_ENABLED=0"
	architectureContainer   = "github.com/samber/do"
	architectureNew         = "New"
	architectureGraph       = "ship/di"
	architectureUpdater     = "github.com/wailsapp/wails/v3/pkg/updater"
	architectureWindows     = "golang.org/x/sys/windows"
	architectureUnix        = "golang.org/x/sys/unix"
	architectureRegistry    = "golang.org/x/sys/windows/registry"
)

type architectureView struct {
	name  string
	tags  string
	env   []string
	tests bool
}

// architectureAppsFeature is the feature the cores of others may import.
const architectureAppsFeature = "apps"

// architectureFeatureEdges declares the only feature-to-feature imports. A new
// edge needs review here; UIs still import only their own feature.
var architectureFeatureEdges = map[string][]string{
	"connect":  {architectureAppsFeature}, // delivers queued app packages and invalidates the app registry
	"store":    {architectureAppsFeature}, // marks installed store apps
	"updates":  {architectureAppsFeature}, // reports installed app versions
	"workouts": {"connect"},               // returns the pulled workout file
}

// architectureAdapterCalls declares, by feature, what its adapters call beside
// actions, leases and the helpers of their interface: the wording and counts of
// a returned result, input parsing. Any other use case is an action.
var architectureAdapterCalls = map[string][]string{
	// The wording of an installation's result, and the review of a prepared
	// rollback, which the window holds until the user confirms it.
	"application": {"application.InstallationOutcome.Incomplete", "application.InstallationOutcome.Resolved", "application.InstallationOutcome.Summary", "application.PreparedRollback.View", "application.PreparedRollback.Close"},
	// One field of a returned schema.
	architectureAppsFeature: {"ciqstore.Schema.Get"},
	// The end of a started sync, counts in its result, and the admission of a
	// status request without a watch.
	"connect": {"connect.SyncJob.Wait", "connect.Written", "lifecycle.Gate.Enter"},
	// Input, wording, and where an exported file goes.
	"health": {"health.DayRange", "health.FormatDuration", "health.SportName", "health.DailyHealth.Lacks"},
	// Input.
	"settings": {"settings.ParseChangeSpec"},
	// The watch's model, which the store filters by.
	"store": {"watchsession.Session.DeviceXML"},
	// Whether the connection reads raw operations, and the kind of an object.
	"watch": {"watchsession.Session.SupportsRawMTP", "device.MTPObject.IsDir"},
	// Wording and counts of a result.
	"workouts": {"workouts.MuscleNames", "workouts.WorkoutSpec.Exercises", "workouts.Written"},
}

// architectureOwner lists constructors of process-wide owners and the exact
// packages, beside the defining one, that may call them. Any other caller would
// create a second owner of the watch, its jobs or the account store.
type architectureOwner struct {
	pkg     string
	names   []string
	callers []string
}

const (
	ownerApp     = "internal/app"
	ownerProcess = ownerApp + "/process"
)

var architectureOwners = []architectureOwner{
	{pkg: ownerProcess, names: []string{architectureNew}, callers: []string{ownerApp}},
	{pkg: "internal/ship/watchsession", names: []string{"NewManager", "NewManagerWithGate"}, callers: []string{ownerProcess}},
	{pkg: "internal/containers/connect", names: []string{"NewSyncCoordinator"}, callers: []string{ownerProcess}},
	{pkg: "internal/containers/health", names: []string{"NewActivityCoordinator"}, callers: []string{ownerProcess}},
	{pkg: "internal/ship/gc", names: []string{architectureNew}, callers: []string{ownerApp, "internal/ship/testdump"}},
}

// architectureRoot finds the module above the working directory, which go test
// and the Windows runner set to the package directory; the source path recorded
// at build time does not exist where a cross-compiled test runs. Loading
// packages needs the go command, so a host without it skips the gate.
func architectureRoot(t *testing.T) string {
	t.Helper()

	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("architecture gate needs the go command: %v", err)
	}

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("module root: %v", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("module root: no go.mod above the working directory")
		}

		dir = parent
	}
}

func loadArchitecture(ctx context.Context, t *testing.T, view architectureView, mode packages.LoadMode, patterns ...string) []*packages.Package {
	t.Helper()

	cfg := &packages.Config{Context: ctx, Dir: architectureRoot(t), Mode: mode, Env: append(os.Environ(), view.env...), BuildFlags: []string{"-mod=readonly"}, Tests: view.tests}
	// Active views must inspect the same build as the running suite. Reusing its
	// export data also avoids compiling an uninstrumented desktop dependency tree.
	if architectureRaceEnabled && len(view.env) == 0 {
		cfg.BuildFlags = append(cfg.BuildFlags, "-race")
	}

	if view.tags != "" {
		cfg.BuildFlags = append(cfg.BuildFlags, "-tags="+view.tags)
	}

	loaded, err := packages.Load(cfg, patterns...)
	if err != nil {
		t.Fatalf("load %s architecture: %v", view.name, err)
	}

	if len(loaded) == 0 {
		t.Fatalf("%s architecture matched no packages", view.name)
	}

	for _, pkg := range loaded {
		for _, issue := range pkg.Errors {
			t.Errorf("%s: %s", view.name, issue)
		}
	}

	if t.Failed() {
		t.FailNow()
	}

	t.Logf("%s: %d packages", view.name, len(loaded))

	return loaded
}

func TestArchitecture(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)

	patterns := []string{"./cmd/...", "./internal/...", "./tools/..."}

	active := architectureView{name: "active", tags: architectureBuildTags}

	unused := map[string]bool{}

	for feature, calls := range architectureAdapterCalls {
		for _, call := range calls {
			unused[feature+" "+call] = true
		}
	}

	for _, pkg := range loadArchitecture(ctx, t, active, packages.LoadSyntax, patterns...) {
		checkArchitecturePackage(t, pkg, true)

		for _, issue := range slices.Concat(architectureActionViolations(pkg.Types), architectureLayerViolations(pkg.Types), architectureSharedActions(pkg.Types, pkg.Syntax, pkg.TypesInfo, pkg.Fset)) {
			t.Error(issue)
		}

		if architectureFeatureUI(pkg.PkgPath) {
			for _, object := range pkg.TypesInfo.Uses {
				if fn, ok := object.(*types.Func); ok && fn.Pkg() != nil {
					delete(unused, architectureFeature(pkg.PkgPath)+" "+architectureCallName(fn))
				}
			}
		}
	}

	for call := range unused {
		t.Errorf("architectureAdapterCalls declares %s, which no adapter calls", call)
	}

	t.Run("tests", func(t *testing.T) {
		t.Parallel()

		// Test-only packages under tests/ have no production view.
		view := architectureView{name: "tests", tags: architectureBuildTags, tests: true}
		for _, pkg := range loadArchitecture(ctx, t, view, packages.NeedName|packages.NeedImports, append(patterns, "./tests/...")...) {
			checkArchitectureTestPackage(t, pkg)
		}
	})

	for _, view := range []architectureView{
		{name: "linux portable", env: []string{"GOOS=linux", architectureCGODisabled}},
		{name: "linux desktop", tags: "desktop,production,gtk3", env: []string{"GOOS=linux", "CGO_ENABLED=1"}},
		{name: "windows desktop", tags: "desktop,production", env: []string{"GOOS=windows", architectureCGODisabled}},
	} {
		t.Run(view.name, func(t *testing.T) {
			t.Parallel()
			// Import metadata excludes generated cgo files and never executes another OS.
			// Typed checks use the active build above; native CI repeats them there.
			for _, pkg := range loadArchitecture(ctx, t, view, packages.NeedName|packages.NeedFiles|packages.NeedImports, patterns...) {
				checkArchitecturePackage(t, pkg, false)
			}
		})
	}
}

func checkArchitecturePackage(t *testing.T, pkg *packages.Package, typed bool) {
	t.Helper()

	var violations []string

	if reason := architectureForbiddenPackage(pkg.PkgPath); reason != "" {
		violations = append(violations, pkg.PkgPath+": "+reason)
	}

	for imported := range pkg.Imports {
		if reason := architectureImportViolation(pkg.PkgPath, imported); reason != "" {
			violations = append(violations, pkg.PkgPath+" -> "+imported+": "+reason)
		}
	}

	if typed {
		violations = append(violations, architectureTypedViolations(pkg.PkgPath, pkg.TypesInfo, pkg.Fset)...)
		violations = append(violations, architectureRouteViolations(pkg.Syntax, pkg.TypesInfo, pkg.Fset)...)
	}

	sort.Strings(violations)

	for _, issue := range violations {
		t.Error(issue)
	}
}

// checkArchitectureTestPackage applies the test rules to a package compiled
// with its test files; the generated test main is skipped.
func checkArchitectureTestPackage(t *testing.T, pkg *packages.Package) {
	t.Helper()

	if strings.HasSuffix(pkg.PkgPath, ".test") {
		return
	}

	var violations []string

	for imported := range pkg.Imports {
		if reason := architectureTestImportViolation(pkg.PkgPath, imported); reason != "" {
			violations = append(violations, pkg.ID+" -> "+imported+": "+reason)
		}
	}

	sort.Strings(violations)

	for _, issue := range violations {
		t.Error(issue)
	}
}

// architectureTestImportViolation keeps feature tests inside the production
// feature boundaries. Shell and infrastructure tests are not checked: they may
// drive the production composition (desktop runs app.ServeListener) or the
// transport helper app injects into them (updatetransport probes through mcpx).
func architectureTestImportViolation(from, to string) string {
	feature := architectureFeature(strings.TrimSuffix(from, "_test"))
	if feature == "" {
		return ""
	}

	if architectureWithin(to, architectureModule+"/"+ownerApp) {
		return "feature tests cannot import app"
	}

	if other := architectureFeature(to); other != "" && other != feature && !architectureFeatureEdge(feature, other) {
		return "feature tests may import another feature only through a declared edge"
	}

	return ""
}

// architectureForbiddenPackage names packages that must not exist. The
// application feature has no HTTP or MCP adapter, so neither transport can
// reach installation or maintenance.
func architectureForbiddenPackage(path string) string {
	rel := architectureInternal(path)
	if architectureWithin(rel, "containers/application/ui/http") || architectureWithin(rel, "containers/application/ui/mcp") {
		return "the application feature has no HTTP or MCP adapter"
	}

	return ""
}

func architectureFeatureEdge(from, to string) bool {
	return slices.Contains(architectureFeatureEdges[from], to)
}

func architectureShell(path string) bool {
	rel := architectureInternal(path)

	return architectureWithin(rel, "ship/web") || architectureWithin(rel, "ship/mcpserver") || architectureWithin(rel, "ship/desktop")
}

func architectureWithin(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func architectureInternal(path string) string {
	return strings.TrimPrefix(path, architectureModule+"/internal/")
}

func architectureFeature(path string) string {
	rel := architectureInternal(path)
	if !strings.HasPrefix(rel, "containers/") {
		return ""
	}

	feature, _, _ := strings.Cut(strings.TrimPrefix(rel, "containers/"), "/")

	return feature
}

func architectureFeatureUI(path string) bool {
	return architectureFeature(path) != "" && (strings.Contains(path, "/ui/") || strings.HasSuffix(path, "/ui"))
}

// architectureProvider reports the package that registers a feature in the
// dependency container.
func architectureProvider(path string) bool {
	feature := architectureFeature(path)

	return feature != "" && architectureInternal(path) == "containers/"+feature+"/provider"
}

func architectureTransport(path string) bool {
	rel := architectureInternal(path)
	for _, prefix := range []string{"ship/httpx", "ship/mcpx", "ship/clix"} {
		if architectureWithin(rel, prefix) {
			return true
		}
	}

	return architectureShell(path) || architectureFeatureUI(path)
}

func architectureInfrastructure(path string) bool {
	return architectureWithin(architectureInternal(path), "ship") && !architectureShell(path)
}

func architectureCore(path string) bool {
	return !architectureTransport(path) && !architectureProvider(path) && (architectureInfrastructure(path) || architectureFeature(path) != "")
}

func architectureImportViolation(from, to string) string {
	if architectureWithin(to, architectureModule+"/"+ownerApp) && !architectureWithin(from, architectureModule+"/cmd") && !architectureWithin(from, architectureModule+"/"+ownerApp) {
		return "only entry points and app wiring may import app"
	}

	if reason := architectureRestrictedImport(from, to); reason != "" {
		return reason
	}

	if architectureInfrastructure(from) && (architectureFeature(to) != "" || architectureShell(to)) {
		return "infrastructure cannot depend on features or server/native shells"
	}

	if architectureShell(from) {
		return architectureShellImportViolation(from, to)
	}

	if architectureProvider(from) {
		return architectureProviderImportViolation(from, to)
	}

	if architectureCore(from) {
		return architectureCoreImportViolation(from, to)
	}

	if architectureFeatureUI(from) {
		return architectureFeatureUIImportViolation(from, to)
	}

	return ""
}

// architectureRestrictedImport covers packages that must not exist and
// packages only some importers may reach.
func architectureRestrictedImport(from, to string) string {
	for _, path := range []string{from, to} {
		if reason := architectureForbiddenPackage(path); reason != "" {
			return reason
		}
	}

	if architectureWithin(to, architectureContainer) && architectureInternal(from) != architectureGraph {
		return "only ship/di imports the container library"
	}

	// Actions, adapters and shells get their dependencies as plain values.
	if architectureInternal(to) == architectureGraph && !architectureProvider(from) && !architectureWithin(architectureInternal(from), "app") {
		return "only providers and app see the service graph"
	}

	if architectureProvider(to) && !architectureWithin(architectureInternal(from), "app/container") {
		return "only the container registers a provider"
	}

	// The fixtures import testing; the views checked here load no test files,
	// so any import they see comes from production code.
	if architectureWithin(architectureInternal(to), "ship/testdump") && !architectureWithin(architectureInternal(from), "ship/testdump") {
		return "only tests may import the dump fixtures"
	}

	if architectureFeature(from) == "application" && (architectureWithin(architectureInternal(to), "ship/watchsession") || architectureWithin(architectureInternal(to), "ship/device")) {
		return "the application feature owns no watch session or device"
	}

	return ""
}

// architectureShellImportViolation keeps features and the account client
// behind the registrars app supplies. The native shell reaches the server
// through its local backend.
func architectureShellImportViolation(from, to string) string {
	if architectureFeature(to) != "" {
		return "shells receive feature registrations from app"
	}

	if architectureWithin(architectureInternal(to), "ship/gc") {
		return "shells reach the account only through app's feature registrations"
	}

	if architectureWithin(architectureInternal(from), "ship/desktop") && architectureShell(to) && !architectureWithin(architectureInternal(to), "ship/desktop") {
		return "the native shell imports neither the web nor the MCP shell"
	}

	return ""
}

func architectureFeatureUIImportViolation(from, to string) string {
	if architectureShell(to) {
		return "a feature UI cannot import server or native shells"
	}

	if architectureFeature(to) != "" && architectureFeature(from) != architectureFeature(to) {
		return "a feature UI may import only its own feature"
	}

	return ""
}

// architectureProviderImportViolation keeps a provider to its own feature: what
// it needs from another comes from the container by type.
func architectureProviderImportViolation(from, to string) string {
	if architectureShell(to) {
		return "a provider cannot import server or native shells"
	}

	if architectureFeature(to) != "" && architectureFeature(from) != architectureFeature(to) {
		return "a provider registers its own feature only"
	}

	return architectureLibraryViolation(from, to)
}

// architectureLibraryViolation reports a third-party import without an allowance.
func architectureLibraryViolation(from, to string) string {
	if !strings.HasPrefix(to, architectureModule+"/") && strings.Contains(strings.Split(to, "/")[0], ".") && !architectureApprovedLibrary(from, to) {
		return "a third-party dependency needs an explicit reviewed allowance"
	}

	return ""
}

func architectureCoreImportViolation(from, to string) string {
	if architectureTransport(to) {
		return "core cannot import transport adapters"
	}

	if feature, other := architectureFeature(from), architectureFeature(to); feature != "" && other != "" && other != feature && !architectureFeatureEdge(feature, other) {
		return "feature core may import another feature only through a declared edge"
	}

	return architectureLibraryViolation(from, to)
}

func architectureApprovedLibrary(from, to string) bool {
	// The release transport uses the headless updater and native parent-process
	// handles. Exact packages exclude providers, registry and the native runtime.
	if architectureInternal(from) == "ship/updatetransport" {
		return to == architectureUpdater || to == architectureUnix || to == architectureWindows
	}
	// Read-only installation inventory may query this exact registry package.
	if architectureInternal(from) == "ship/hostinfo" && to == architectureRegistry {
		return true
	}
	// File protection and console hiding call this exact package, not registry.
	switch architectureInternal(from) {
	case "ship/hostfile", "ship/hostexec":
		return to == architectureWindows
	}

	allow := map[string][]string{
		"ship/device/mtp":        {"github.com/google/gousb"},
		"ship/ciqstore":          {"golang.org/x/net/html"},
		architectureGraph:        {architectureContainer},
		"ship/gc":                {"golang.org/x/net/publicsuffix"},
		"containers/application": {"golang.org/x/mod/semver"}, // pinned SemVer policy without the Wails runtime
	}
	for owner, libraries := range allow {
		if !architectureWithin(architectureInternal(from), owner) {
			continue
		}

		for _, prefix := range libraries {
			if architectureWithin(to, prefix) {
				return true
			}
		}
	}

	return false
}

func architectureHTTPRole(name string) bool {
	switch name {
	case "Handler", "HandlerFunc", "ResponseWriter", "ServeMux", "Server", "NewServeMux",
		"Handle", "HandleFunc", "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS", "ServeHTTP",
		"FileServer", "FileServerFS", "ServeFile", "ServeFileFS", "ServeContent", "Redirect", "Error",
		"NotFound", "NotFoundHandler", "StripPrefix", "TimeoutHandler", "MaxBytesHandler", "MaxBytesReader",
		"CrossOriginProtection", "NewCrossOriginProtection", "Shutdown", "RegisterOnShutdown":
		return true
	default:
		return false
	}
}

// architectureLeased are the types that live as long as a lease or a connection,
// not as long as the process. A graph holds the function that makes one.
var architectureLeased = []string{
	"watchsession.Session", "watchsession.Lease", "watchsession.ConnectionEpoch",
	"connect.Cloud", "apps.SchemaCache", "health.AccountAccess", "workouts.Delivery",
}

// architectureRegistrations checks the type arguments of a function of ship/di.
func architectureRegistrations(pkg string, call types.Instance) []string {
	if architectureInternal(pkg) != architectureGraph {
		return nil
	}

	var violations []string

	for typ := range call.TypeArgs.Types() {
		if reason := architectureRegistration(typ); reason != "" {
			violations = append(violations, reason)
		}
	}

	return violations
}

// architectureRegistration reports a service that outlives what it is bound to.
func architectureRegistration(typ types.Type) string {
	if pointer, ok := types.Unalias(typ).(*types.Pointer); ok {
		typ = pointer.Elem()
	}

	name := architectureTypeName(typ)
	if slices.Contains(architectureLeased, name) {
		return name + " belongs to a lease or a connection; register the function that makes it"
	}

	if structure, ok := typ.Underlying().(*types.Struct); ok {
		for field := range structure.Fields() {
			// The package that makes a leased object also has its owner.
			held := architectureTypeName(field.Type())
			if slices.Contains(architectureLeased, held) && strings.Split(held, ".")[0] != strings.Split(name, ".")[0] {
				return name + " holds " + held + ", which belongs to a lease or a connection"
			}
		}
	}

	return ""
}

// architectureTypeName names a type or what it points to as package.Name.
func architectureTypeName(typ types.Type) string {
	if pointer, ok := types.Unalias(typ).(*types.Pointer); ok {
		typ = pointer.Elem()
	}

	named, ok := types.Unalias(typ).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}

	return path.Base(named.Obj().Pkg().Path()) + "." + named.Obj().Name()
}

// architectureOwnerViolation reports a call to an owner constructor outside
// the packages allowed to build that owner.
func architectureOwnerViolation(caller, pkg, name string) string {
	for _, owner := range architectureOwners {
		if pkg != architectureModule+"/"+owner.pkg || !slices.Contains(owner.names, name) || caller == pkg {
			continue
		}

		for _, allowed := range owner.callers {
			if caller == architectureModule+"/"+allowed {
				return ""
			}
		}

		return fmt.Sprintf("%s.%s builds a process-wide owner; only %s may call it", path.Base(owner.pkg), name, strings.Join(owner.callers, ", "))
	}

	return ""
}

// architectureLeaseCall allows taking a lease for an action and giving it back,
// not ending the connection others share.
func architectureLeaseCall(receiver, name string) bool {
	return receiver == "Lease" || receiver == "Manager" && slices.Contains([]string{"Acquire", "Gate", "DropAt"}, name)
}

// architectureAdapterCallViolation reports a function or method an adapter may
// not call, so that a use case cannot hide in one interface.
func architectureAdapterCallViolation(adapter string, fn *types.Func) string {
	target := fn.Pkg().Path()
	if target == adapter || !strings.HasPrefix(target, architectureModule+"/") {
		return ""
	}

	receiver := architectureReceiver(fn)

	switch {
	case architectureFeature(target) != "" && architectureAction(receiver):
		return ""
	case architectureInfrastructure(target) && architectureTransport(target):
		return "" // httpx, mcpx and clix
	case architectureInternal(target) == "ship/watchsession" && architectureLeaseCall(receiver, fn.Name()):
		return ""
	case slices.Contains(architectureAdapterCalls[architectureFeature(adapter)], architectureCallName(fn)):
		return ""
	}

	return fmt.Sprintf("an adapter calls %s; it leaves the work to an action, or declares the call in architectureAdapterCalls", architectureCallName(fn))
}

// architectureActions is the type that holds the ready actions of a core.
const architectureActions = "Actions"

// architectureActionViolations checks a core that hands its adapters ready
// actions in a type named Actions: the type holds nothing else, and each action
// is one use case with its dependencies hidden.
func architectureActionViolations(core *types.Package) []string {
	feature := architectureFeature(core.Path())
	if feature == "" {
		return nil
	}

	if !architectureHasActions(core) {
		if core.Path() == architectureModule+"/internal/containers/"+feature {
			return []string{core.Path() + " has no type Actions, which hands the feature's operations to its adapters"}
		}

		return nil
	}

	var violations []string

	ready := architectureReadyActions(core)

	for _, name := range core.Scope().Names() {
		object, ok := core.Scope().Lookup(name).(*types.TypeName)
		if !ok || !architectureAction(name) && name != architectureActions {
			continue
		}

		if name != architectureActions && !ready[name] {
			violations = append(violations, core.Path()+"."+name+" is not one of the feature's Actions")
		}

		for _, issue := range append(architectureActionFields(object), architectureActionMethods(object)...) {
			violations = append(violations, core.Path()+"."+name+" "+issue)
		}
	}

	return violations
}

// architectureAction reports the name of an action, not of a sub-action.
func architectureAction(name string) bool {
	return strings.HasSuffix(name, "Action") && !strings.HasSuffix(name, "SubAction")
}

// architectureLayerViolations keeps the layers under the actions apart. A
// sub-action is a sequence of tasks that several actions share, so it holds
// tasks and what they need; a task holds neither a sub-action nor another task.
func architectureLayerViolations(core *types.Package) []string {
	if architectureFeature(core.Path()) == "" {
		return nil
	}

	var violations []string

	for _, name := range core.Scope().Names() {
		object, ok := core.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			continue
		}

		structure, ok := object.Type().Underlying().(*types.Struct)
		if !ok {
			continue
		}

		tasks, others := architectureHeldLayers(structure)

		switch {
		case strings.HasSuffix(name, "Task") && len(tasks)+len(others) > 0:
			violations = append(violations, fmt.Sprintf("%s.%s holds %s; a sequence of tasks is a sub-action", core.Path(), name, strings.Join(append(tasks, others...), ", ")))
		case strings.HasSuffix(name, "SubAction") && (len(tasks) == 0 || len(others) > 0):
			violations = append(violations, fmt.Sprintf("%s.%s holds tasks %v and %v; a sub-action holds at least one task and neither an action nor another sub-action", core.Path(), name, tasks, others))
		}
	}

	return violations
}

// architectureHeldLayers names the tasks and the higher layers among the fields.
func architectureHeldLayers(structure *types.Struct) (tasks, others []string) {
	for field := range structure.Fields() {
		name := field.Type().String()
		name = name[strings.LastIndex(name, ".")+1:]

		switch {
		case strings.HasSuffix(name, "Task"):
			tasks = append(tasks, name)
		case strings.HasSuffix(name, "Action"), name == architectureActions:
			others = append(others, name)
		}
	}

	return tasks, others
}

// architectureReadyActions names the types of the fields of Actions.
func architectureReadyActions(core *types.Package) map[string]bool {
	ready := map[string]bool{}

	if structure, ok := core.Scope().Lookup(architectureActions).Type().Underlying().(*types.Struct); ok {
		for field := range structure.Fields() {
			name := field.Type().String()
			ready[name[strings.LastIndex(name, ".")+1:]] = true
		}
	}

	return ready
}

// architectureSharedActions finds a core that uses an action outside New, the
// Actions type and the action's own methods. What two actions share is a task: a
// function, or a type XTask when it keeps ports; a sequence of tasks is a type
// XSubAction.
func architectureSharedActions(core *types.Package, files []*ast.File, info *types.Info, positions *token.FileSet) []string {
	if architectureFeature(core.Path()) == "" || !architectureCore(core.Path()) || !architectureHasActions(core) {
		return nil
	}

	var violations []string

	for _, node := range architectureCoreCode(files) {
		ast.Inspect(node, func(node ast.Node) bool {
			id, ok := node.(*ast.Ident)
			if !ok {
				return true
			}

			if object := info.Uses[id]; object != nil && object.Pkg() != nil && architectureFeature(object.Pkg().Path()) != "" && architectureReachesActions(object) {
				violations = append(violations, fmt.Sprintf("%s: the core uses %s; share a task instead", positions.Position(id.Pos()), object.Name()))
			}

			return true
		})
	}

	return violations
}

// architectureReachesActions reports an action, the set of them and the function
// that builds the set.
func architectureReachesActions(object types.Object) bool {
	switch object := object.(type) {
	case *types.TypeName:
		return architectureAction(object.Name()) || object.Name() == architectureActions
	case *types.Func:
		return object.Name() == architectureNew && object.Signature().Recv() == nil
	default:
		return false
	}
}

// architectureCoreCode returns the declarations that may name no action: all but
// New, the Actions type and the receivers of the actions' own methods.
func architectureCoreCode(files []*ast.File) []ast.Node {
	var nodes []ast.Node

	for _, file := range files {
		for _, declaration := range file.Decls {
			switch declaration := declaration.(type) {
			case *ast.FuncDecl:
				if declaration.Recv == nil && declaration.Name.Name == architectureNew {
					continue
				}

				nodes = append(nodes, declaration.Type)
				if declaration.Body != nil {
					nodes = append(nodes, declaration.Body)
				}
			case *ast.GenDecl:
				for _, spec := range declaration.Specs {
					if named, ok := spec.(*ast.TypeSpec); !ok || named.Name.Name != architectureActions {
						nodes = append(nodes, spec)
					}
				}
			}
		}
	}

	return nodes
}

func architectureActionFields(object *types.TypeName) []string {
	structure, ok := object.Type().Underlying().(*types.Struct)
	if !ok {
		return nil
	}

	var issues []string

	for field := range structure.Fields() {
		switch {
		case object.Name() != architectureActions && field.Exported():
			issues = append(issues, "shows its dependency "+field.Name())
		case object.Name() == architectureActions && !architectureAction(field.Type().String()):
			issues = append(issues, "holds "+field.Name()+", which is not an action")
		}
	}

	return issues
}

func architectureActionMethods(object *types.TypeName) []string {
	methods := types.NewMethodSet(types.NewPointer(object.Type()))

	var issues []string

	if object.Name() != architectureActions && methods.Lookup(object.Pkg(), "Run") == nil {
		issues = append(issues, "has no Run")
	}

	for method := range methods.Methods() {
		if fn := method.Obj(); fn.Exported() && fn.Name() != "Run" && fn.Name() != "Preview" {
			issues = append(issues, "has a second use case, "+fn.Name())
		}
	}

	return issues
}

func architectureHasActions(core *types.Package) bool {
	_, ok := core.Scope().Lookup(architectureActions).(*types.TypeName)

	return ok
}

func architectureCallName(fn *types.Func) string {
	name := path.Base(fn.Pkg().Path()) + "."
	if receiver := architectureReceiver(fn); receiver != "" {
		name += receiver + "."
	}

	return name + fn.Name()
}

// architectureReceiver returns the name of the type fn is a method of, or "".
func architectureReceiver(fn *types.Func) string {
	receiver := fn.Signature().Recv()
	if receiver == nil {
		return ""
	}

	typ := receiver.Type()
	if pointer, ok := typ.(*types.Pointer); ok {
		typ = pointer.Elem()
	}

	if named, ok := typ.(*types.Named); ok {
		return named.Obj().Name()
	}

	return ""
}

func architectureTypedViolations(owner string, info *types.Info, positions *token.FileSet) []string {
	var violations []string

	for id, object := range info.Uses {
		pkg := object.Pkg()
		if pkg == nil {
			continue
		}

		if reason := architectureOwnerViolation(owner, pkg.Path(), object.Name()); reason != "" {
			violations = append(violations, fmt.Sprintf("%s: %s", positions.Position(id.Pos()), reason))
		}

		for _, reason := range architectureRegistrations(pkg.Path(), info.Instances[id]) {
			violations = append(violations, fmt.Sprintf("%s: %s", positions.Position(id.Pos()), reason))
		}

		if fn, ok := object.(*types.Func); ok && architectureFeatureUI(owner) {
			if reason := architectureAdapterCallViolation(owner, fn); reason != "" {
				violations = append(violations, fmt.Sprintf("%s: %s", positions.Position(id.Pos()), reason))
			}
		}

		if name, ok := object.(*types.TypeName); ok && architectureFeatureUI(owner) && architectureAction(name.Name()) && architectureHasActions(pkg) {
			violations = append(violations, fmt.Sprintf("%s: an adapter receives %s ready in %s.Actions", positions.Position(id.Pos()), name.Name(), pkg.Name()))
		}

		if architectureCore(owner) && pkg.Path() == "net/http" && architectureHTTPRole(object.Name()) {
			violations = append(violations, fmt.Sprintf("%s: HTTP server role %s in core", positions.Position(id.Pos()), object.Name()))
		}
	}

	return violations
}
