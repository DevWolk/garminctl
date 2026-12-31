package architecture

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// architectureOpenRoutes are the patterns that accept a changing method
// without httpx.Admit around their handler.
var architectureOpenRoutes = []string{
	"/",                        // the static files of the UI
	"POST /mcp", "DELETE /mcp", // every tool enters the gate by itself
}

// architectureRouteViolations reports the routes that change something and are
// not admitted, so they could run during an update of garminctl.
func architectureRouteViolations(files []*ast.File, info *types.Info, positions *token.FileSet) []string {
	var violations []string

	for _, file := range files {
		called := map[*ast.Ident]bool{}

		ast.Inspect(file, func(node ast.Node) bool {
			// A method value would register routes this test cannot see.
			if name, ok := node.(*ast.Ident); ok && !called[name] {
				if fn, _ := info.Uses[name].(*types.Func); architectureRouteMethod(fn) {
					violations = append(violations, fmt.Sprintf("%s: call %s directly", positions.Position(name.Pos()), name.Name))
				}
			}

			call, ok := node.(*ast.CallExpr)
			if !ok || !architectureRouteMethod(architectureCallee(call, info)) {
				return true
			}

			called[architectureCalleeName(call)] = true

			if reason := architectureRouteViolation(call, info); reason != "" {
				violations = append(violations, fmt.Sprintf("%s: %s", positions.Position(call.Pos()), reason))
			}

			return true
		})
	}

	return violations
}

func architectureRouteMethod(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != "net/http" {
		return false
	}

	name := architectureCallName(fn)

	return name == "http.ServeMux.HandleFunc" || name == "http.ServeMux.Handle"
}

func architectureRouteViolation(call *ast.CallExpr, info *types.Info) string {
	value := info.Types[call.Args[0]].Value
	if value == nil {
		return "a route pattern must be a constant"
	}

	pattern := constant.StringVal(value)
	if strings.HasPrefix(pattern, "GET ") || slices.Contains(architectureOpenRoutes, pattern) {
		return ""
	}

	if handler, ok := ast.Unparen(call.Args[1]).(*ast.CallExpr); ok {
		if fn := architectureCallee(handler, info); fn != nil && fn.Pkg() != nil && architectureCallName(fn) == "httpx.Admit" {
			return ""
		}
	}

	return fmt.Sprintf("route %q can change something; wrap its handler in httpx.Admit", pattern)
}

// architectureCalleeName returns the name a call uses, or nil.
func architectureCalleeName(call *ast.CallExpr) *ast.Ident {
	fun := ast.Unparen(call.Fun)

	// A call may write the type arguments out.
	switch generic := fun.(type) {
	case *ast.IndexExpr:
		fun = generic.X
	case *ast.IndexListExpr:
		fun = generic.X
	}

	switch fun := fun.(type) {
	case *ast.Ident:
		return fun
	case *ast.SelectorExpr:
		return fun.Sel
	default:
		return nil
	}
}

// architectureRegistered returns the patterns of the routes and the names of the
// tools that files register.
func architectureRegistered(files []*ast.File, info *types.Info) []string {
	var names []string

	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}

			var name ast.Expr

			switch {
			case architectureRouteMethod(architectureCallee(call, info)):
				name = call.Args[0]
			case architectureCalls(call, info) == "mcpx.AddTool":
				name = architectureToolFields(call.Args[1])["Name"]
			}

			if value := info.Types[name].Value; value != nil {
				names = append(names, constant.StringVal(value))
			}

			return true
		})
	}

	return names
}

// architectureCallee returns the function or method a call names, or nil.
func architectureCallee(call *ast.CallExpr, info *types.Info) *types.Func {
	fn, _ := info.Uses[architectureCalleeName(call)].(*types.Func)

	return fn
}

func TestArchitectureRouteRules(t *testing.T) {
	t.Parallel()

	imports := architectureFixtureImporter{}
	for _, pkg := range loadArchitecture(t.Context(), t, architectureView{name: "route fixtures"}, packages.LoadTypes, "net/http", architectureModule+"/internal/ship/httpx") {
		imports[pkg.PkgPath] = pkg.Types
	}

	const head = `import ("net/http"; "github.com/DevWolk/garminctl/internal/ship/httpx"); var _ = httpx.Admit; func h(http.ResponseWriter, *http.Request) {}; `

	for _, tt := range []struct {
		name, code string
		forbidden  bool
	}{
		{name: "admitted change", code: `func r(mux *http.ServeMux) { mux.HandleFunc("POST /api/x", httpx.Admit(nil, h)) }`},
		{name: "read", code: `func r(mux *http.ServeMux) { mux.HandleFunc("GET /api/x", h) }`},
		{name: "static files", code: `func r(mux *http.ServeMux) { mux.Handle("/", http.HandlerFunc(h)) }`},
		{name: "change without the gate", code: `func r(mux *http.ServeMux) { mux.HandleFunc("POST /api/x", h) }`, forbidden: true},
		{name: "PUT without the gate", code: `func r(mux *http.ServeMux) { mux.HandleFunc("PUT /api/x", h) }`, forbidden: true},
		{name: "DELETE without the gate", code: `func r(mux *http.ServeMux) { mux.HandleFunc("DELETE /api/x", h) }`, forbidden: true},
		{name: "PATCH without the gate", code: `func r(mux *http.ServeMux) { mux.HandleFunc("PATCH /api/x", h) }`, forbidden: true},
		{name: "pattern without a method", code: `func r(mux *http.ServeMux) { mux.HandleFunc("/api/x", h) }`, forbidden: true},
		{name: "handler value", code: `func r(mux *http.ServeMux) { mux.Handle("POST /api/x", http.HandlerFunc(h)) }`, forbidden: true},
		{name: "another name for the mux", code: `func r(routes *http.ServeMux) { routes.HandleFunc("POST /api/x", h) }`, forbidden: true},
		{name: "named pattern", code: `const p = "POST /api/x"; func r(mux *http.ServeMux) { mux.HandleFunc(p, h) }`, forbidden: true},
		{name: "method value", code: `func r(mux *http.ServeMux) { register := mux.HandleFunc; register("POST /api/x", h) }`, forbidden: true},
		{name: "computed pattern", code: `func r(mux *http.ServeMux, p string) { mux.HandleFunc(p, httpx.Admit(nil, h)) }`, forbidden: true},
		{name: "another wrapper", code: `func wrap(http.HandlerFunc) http.HandlerFunc { return h }; func r(mux *http.ServeMux) { mux.HandleFunc("POST /api/x", wrap(h)) }`, forbidden: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file, info, positions := architectureTypeFixture(t, architectureSettings+"/ui/http", head+tt.code, imports)

			violations := architectureRouteViolations([]*ast.File{file}, info, positions)
			if (len(violations) > 0) != tt.forbidden {
				t.Fatalf("violations=%v forbidden=%t", violations, tt.forbidden)
			}
		})
	}
}
