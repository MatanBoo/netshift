package daemon

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRouteWritesStayBehindGuard fails if daemon code writes default routes
// without going through commitRoutes.
func TestRouteWritesStayBehindGuard(t *testing.T) {
	// desktop.go may install or delete the route netshift itself added.
	// Every other writer, including applyDesktopRoutes, stays in routewrite.go.
	desktopWriters := map[string]bool{
		"InstallDesktopDefault": true,
		"DeleteDesktopDefault":  true,
	}
	allowed := map[string]bool{
		"routewrite.go": true,
	}
	forbidden := map[string]bool{
		"applyRoutePlan":        true,
		"ReconcilePlan":         true,
		"InstallDesktopDefault": true,
		"DeleteDesktopDefault":  true,
		"DropRemoved":           true,
		"reconcileServerRoutes": true,
		"applyDesktopRoutes":    true,
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if allowed[name] {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn := callName(call.Fun)
			if name == "desktop.go" && desktopWriters[fn] {
				return true
			}
			if forbidden[fn] {
				t.Errorf("%s calls %s; route writes must go through commitRoutes", filepath.Base(name), fn)
			}
			return true
		})
	}
}

func callName(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	default:
		return ""
	}
}
