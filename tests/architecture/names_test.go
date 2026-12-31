package architecture

import (
	"go/types"
	"path"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// architectureDeclaredNames returns every name the lists of this package hold,
// each with the list it is in. A type that was renamed or moved leaves its old
// name behind, and the rule about it would stop checking without a word.
func architectureDeclaredNames() map[string]bool {
	declared := map[string]bool{}

	for feature, calls := range architectureAdapterCalls {
		for _, call := range calls {
			declared[architectureCallEntry(feature, call)] = true
		}
	}

	for feature, others := range architectureFeatureEdges {
		for _, other := range others {
			declared[architectureEdgeEntry(feature, other)] = true
		}
	}

	for _, name := range architectureLeased {
		declared[architectureLeasedEntry(name)] = true
	}

	for _, owner := range architectureOwners {
		for _, name := range owner.names {
			declared[architectureOwnerEntry(owner.pkg, name)] = true
		}

		for _, caller := range owner.callers {
			declared[architectureCallerEntry(owner.pkg, caller)] = true
		}
	}

	for _, name := range slices.Concat(architectureOpenRoutes, architectureOpenTools) {
		declared[architectureOpenEntry(name)] = true
	}

	return declared
}

func architectureCallEntry(feature, call string) string {
	return "architectureAdapterCalls: " + feature + " calls " + call
}

func architectureEdgeEntry(feature, other string) string {
	return "architectureFeatureEdges: " + feature + " imports " + other
}

func architectureLeasedEntry(name string) string { return "architectureLeased: " + name }

func architectureOpenEntry(name string) string {
	return "architectureOpenRoutes or architectureOpenTools: " + name
}

func architectureOwnerEntry(pkg, name string) string {
	return "architectureOwners: " + pkg + " has " + name
}

func architectureCallerEntry(pkg, caller string) string {
	return "architectureOwners: " + caller + " builds " + pkg
}

// architectureStrikeUsed takes the names that pkg gives a meaning off the list.
func architectureStrikeUsed(declared map[string]bool, pkg *packages.Package) {
	feature, rel := architectureFeature(pkg.PkgPath), strings.TrimPrefix(pkg.PkgPath, architectureModule+"/")

	for imported := range pkg.Imports {
		delete(declared, architectureEdgeEntry(feature, architectureFeature(imported)))
	}

	for _, name := range pkg.Types.Scope().Names() {
		delete(declared, architectureLeasedEntry(path.Base(rel)+"."+name))
		delete(declared, architectureOwnerEntry(rel, name))
	}

	for _, name := range architectureRegistered(pkg.Syntax, pkg.TypesInfo) {
		delete(declared, architectureOpenEntry(name))
	}

	for _, object := range pkg.TypesInfo.Uses {
		fn, ok := object.(*types.Func)
		if !ok || fn.Pkg() == nil {
			continue
		}

		if architectureFeatureUI(pkg.PkgPath) {
			delete(declared, architectureCallEntry(feature, architectureCallName(fn)))
		}

		delete(declared, architectureCallerEntry(architectureOwnerBuiltBy(fn), rel))
	}
}

// architectureOwnerBuiltBy returns the package of the owner that fn constructs,
// or nothing.
func architectureOwnerBuiltBy(fn *types.Func) string {
	for _, owner := range architectureOwners {
		if fn.Pkg().Path() == architectureModule+"/"+owner.pkg && slices.Contains(owner.names, fn.Name()) {
			return owner.pkg
		}
	}

	return ""
}

// Which system a library is for decides which build imports it, so this looks at
// the builds for Linux and for Windows.
func TestArchitectureLibrariesAreUsed(t *testing.T) {
	t.Parallel()

	unused := map[string]bool{}

	for from, libraries := range architectureLibraries {
		for _, to := range libraries {
			unused[from+" imports "+to] = true
		}
	}

	for _, view := range []architectureView{
		{name: "linux desktop", tags: "desktop,production,gtk3", env: []string{architectureLinux, "CGO_ENABLED=1"}},
		{name: "windows desktop", tags: "desktop,production", env: []string{"GOOS=windows", architectureCGODisabled}},
	} {
		for _, pkg := range loadArchitecture(t.Context(), t, view, packages.NeedName|packages.NeedImports, "./internal/...") {
			for to := range pkg.Imports {
				delete(unused, architectureInternal(pkg.PkgPath)+" imports "+to)
			}
		}
	}

	for entry := range unused {
		t.Errorf("architectureLibraries: %s: nothing in the code matches it, so the import would come back without a review", entry)
	}
}
