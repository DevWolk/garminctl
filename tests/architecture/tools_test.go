package architecture

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"
)

// architectureOpenTools are the tools that change something although their
// handler is not mcpx.WithWatch or mcpx.WithAccount.
var architectureOpenTools = []string{
	"cloud_sync", // the sync job enters the gate by itself
}

// architectureToolViolations reports the MCP tools that change something and are
// not admitted, so they could run while the server stops.
func architectureToolViolations(files []*ast.File, info *types.Info, positions *token.FileSet) []string {
	var violations []string

	for _, file := range files {
		called := map[*ast.Ident]bool{}

		ast.Inspect(file, func(node ast.Node) bool {
			// A function value would register tools this test cannot see.
			if name, ok := node.(*ast.Ident); ok && !called[name] {
				if fn, _ := info.Uses[name].(*types.Func); fn != nil && fn.Pkg() != nil && architectureCallName(fn) == "mcpx.AddTool" {
					violations = append(violations, fmt.Sprintf("%s: call %s directly", positions.Position(name.Pos()), name.Name))
				}
			}

			call, ok := node.(*ast.CallExpr)
			if !ok || architectureCalls(call, info) != "mcpx.AddTool" {
				return true
			}

			called[architectureCalleeName(call)] = true

			if reason := architectureToolViolation(call, info); reason != "" {
				violations = append(violations, fmt.Sprintf("%s: %s", positions.Position(call.Pos()), reason))
			}

			return true
		})
	}

	return violations
}

func architectureToolViolation(call *ast.CallExpr, info *types.Info) string {
	fields := architectureToolFields(call.Args[1])
	name := info.Types[fields["Name"]].Value

	if name == nil {
		return "declare the tool in the call, with a constant name"
	}

	switch architectureCalls(fields["Annotations"], info) {
	case "mcpx.ReadOnly":
		return ""
	case "mcpx.Writes":
	default:
		return fmt.Sprintf("tool %s: annotate it with mcpx.ReadOnly or mcpx.Writes", name)
	}

	if handler := architectureCalls(call.Args[2], info); handler == "mcpx.WithWatch" || handler == "mcpx.WithAccount" || slices.Contains(architectureOpenTools, constant.StringVal(name)) {
		return ""
	}

	return fmt.Sprintf("tool %s changes something; its handler is mcpx.WithWatch or mcpx.WithAccount", name)
}

// architectureToolFields returns the fields of a tool written as &mcp.Tool{...}.
func architectureToolFields(tool ast.Expr) map[string]ast.Expr {
	fields := map[string]ast.Expr{}

	address, ok := ast.Unparen(tool).(*ast.UnaryExpr)
	if !ok {
		return fields
	}

	literal, ok := address.X.(*ast.CompositeLit)
	if !ok {
		return fields
	}

	for _, element := range literal.Elts {
		if field, ok := element.(*ast.KeyValueExpr); ok {
			if key, ok := field.Key.(*ast.Ident); ok {
				fields[key.Name] = field.Value
			}
		}
	}

	return fields
}

// architectureCalls names the function an expression calls, or is empty.
func architectureCalls(expr ast.Expr, info *types.Info) string {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return ""
	}

	fn := architectureCallee(call, info)
	if fn == nil || fn.Pkg() == nil {
		return ""
	}

	return architectureCallName(fn)
}

func TestArchitectureToolRules(t *testing.T) {
	t.Parallel()

	imports := architectureFixtureImporter{}
	for _, pkg := range loadArchitecture(t.Context(), t, architectureView{name: "tool fixtures"}, packages.LoadTypes, "context", "github.com/modelcontextprotocol/go-sdk/mcp", architectureModule+"/internal/ship/mcpx") {
		imports[pkg.PkgPath] = pkg.Types
	}

	const head = `import ("context"; "github.com/modelcontextprotocol/go-sdk/mcp"; "github.com/DevWolk/garminctl/internal/ship/mcpx")
type in struct{}
type out struct{}
func plain(context.Context, *mcp.CallToolRequest, in) (*mcp.CallToolResult, out, error) { return nil, out{}, nil }
func body(context.Context, in) (out, error) { return out{}, nil }
var gate mcpx.Admitter; var bind mcpx.Binder
`

	for _, tt := range []struct {
		name, code string
		forbidden  bool
	}{
		{name: "admitted change", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x", Annotations: mcpx.Writes("X", false, true)}, mcpx.WithAccount(gate, bind, body)) }`},
		{name: "read", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x", Annotations: mcpx.ReadOnly("X", true)}, plain) }`},
		{name: "declared job", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "cloud_sync", Annotations: mcpx.Writes("X", false, true)}, plain) }`},
		{name: "change without the gate", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x", Annotations: mcpx.Writes("X", false, true)}, plain) }`, forbidden: true},
		{name: "another wrapper", code: `func wrap() mcp.ToolHandlerFor[in, out] { return plain }; func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x", Annotations: mcpx.Writes("X", false, true)}, wrap()) }`, forbidden: true},
		{name: "no annotations", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x"}, plain) }`, forbidden: true},
		{name: "annotations of its own", code: `func r(s *mcpx.Server) { mcpx.AddTool(s, &mcp.Tool{Name: "x", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, plain) }`, forbidden: true},
		{name: "type arguments written out", code: `func r(s *mcpx.Server) { mcpx.AddTool[in, out](s, &mcp.Tool{Name: "x", Annotations: mcpx.Writes("X", false, true)}, plain) }`, forbidden: true},
		{name: "one type argument written out", code: `func r(s *mcpx.Server) { mcpx.AddTool[in](s, &mcp.Tool{Name: "x", Annotations: mcpx.Writes("X", false, true)}, plain) }`, forbidden: true},
		{name: "function value", code: `func r(s *mcpx.Server) { add := mcpx.AddTool[in, out]; add(s, &mcp.Tool{Name: "x", Annotations: mcpx.ReadOnly("X", true)}, plain) }`, forbidden: true},
		{name: "tool from a variable", code: `func r(s *mcpx.Server, tool *mcp.Tool) { mcpx.AddTool(s, tool, plain) }`, forbidden: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file, info, positions := architectureTypeFixture(t, architectureSettings+"/ui/mcp", head+tt.code, imports)

			violations := architectureToolViolations([]*ast.File{file}, info, positions)
			if (len(violations) > 0) != tt.forbidden {
				t.Fatalf("violations=%v forbidden=%t", violations, tt.forbidden)
			}
		})
	}
}
