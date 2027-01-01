package daemon

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestRouteWritesStayBehindGuard fails if daemon, DHCP, or another package
// writes default routes outside the guard allowlist. Type info catches
// d.routes.Apply, netlink mutators, and function values of those writers.
func TestRouteWritesStayBehindGuard(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
	for _, dir := range packageDirs(t, root) {
		relDir, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		relDir = filepath.ToSlash(relDir)
		if relDir == "internal/route" || strings.HasPrefix(relDir, "internal/route/") {
			continue
		}
		files := parsePackageFiles(t, fset, dir)
		if len(files) == 0 {
			continue
		}
		pkgPath := "github.com/MatanBoo/netshift/" + relDir
		info := &types.Info{
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		var typeErrs []string
		conf := types.Config{
			Importer: importer.ForCompiler(fset, "source", nil),
			Error: func(err error) {
				typeErrs = append(typeErrs, err.Error())
			},
		}
		if _, err := conf.Check(pkgPath, fset, files, info); err != nil && len(typeErrs) == 0 {
			typeErrs = append(typeErrs, err.Error())
		}
		if len(typeErrs) > 0 {
			t.Fatalf("type-check %s: %s", relDir, strings.Join(typeErrs, "; "))
		}

		for _, file := range files {
			rel := relPath(t, root, fset, file)
			if guardFile(rel) {
				continue
			}
			checkRouteWrites(t, rel, file, info)
		}
	}
}

func checkRouteWrites(t *testing.T, rel string, file *ast.File, info *types.Info) {
	t.Helper()
	for _, hit := range routeWriteHits(rel, file, info) {
		t.Errorf("%s", hit)
	}
}

func routeWriteHits(rel string, file *ast.File, info *types.Info) []string {
	var hits []string
	parents := parentMap(file)
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			name, pkgPath := resolvedCall(node.Fun, info)
			if forbiddenWrite(rel, name, pkgPath) || syntacticWrite(node.Fun) != "" {
				if name == "" {
					name = syntacticWrite(node.Fun)
				}
				hits = append(hits, rel+" calls "+qualified(pkgPath, name))
			}
		case *ast.SelectorExpr:
			if isCallFun(parents, node) {
				return true
			}
			name, pkgPath := resolvedSelector(node, info)
			if forbiddenWrite(rel, name, pkgPath) || syntacticWrite(node) != "" {
				if name == "" {
					name = syntacticWrite(node)
				}
				hits = append(hits, rel+" uses "+qualified(pkgPath, name))
			}
		case *ast.Ident:
			if isCallFun(parents, node) || isSelectorSel(parents, node) || isFuncName(parents, node) {
				return true
			}
			obj := info.Uses[node]
			if obj != nil && forbiddenWrite(rel, obj.Name(), objectPackage(obj)) {
				hits = append(hits, rel+" uses "+obj.Name())
				return true
			}
			if syntacticWrite(node) != "" {
				hits = append(hits, rel+" uses "+node.Name)
			}
		}
		return true
	})
	return hits
}

func forbiddenWrite(rel, name, pkgPath string) bool {
	if name == "" {
		return false
	}
	switch pkgPath {
	case "github.com/vishvananda/netlink":
		return name == "RouteAdd" || name == "RouteDel" || name == "RouteReplace" || name == "RouteChange"
	case "github.com/MatanBoo/netshift/internal/route":
		switch name {
		case "Apply", "Reconcile", "ReconcilePlan", "GuardPlan", "DropRemoved", "DropDefaults",
			"InstallDesktopDefault", "DeleteDesktopDefault", "RestoreSavedDefault", "RaiseDefaultMetric",
			"RefreshLinkGateway", "EnsureHostDefault":
			return true
		}
	}
	if strings.HasPrefix(rel, "internal/daemon/") {
		switch name {
		case "applyRoutePlan", "reconcileServerRoutes", "applyDesktopRoutes", "applyIPv6",
			"applyRemovedInterfaceRoutes", "dropRemovedInterfaceRoutes", "keepPrimaryPreferred",
			"restoreDesktopDefaults", "retargetLeaseGateway", "installDesktopRoute":
			return pkgPath == "" || strings.HasSuffix(pkgPath, "/internal/daemon") || pkgPath == "daemon"
		}
	}
	return false
}

func guardFile(rel string) bool {
	switch rel {
	case "internal/daemon/routewrite.go", "internal/daemon/routeguard.go", "internal/daemon/desktop.go",
		"internal/ipv6/netlink_linux.go", "internal/ipv6/netlink_other.go", "internal/vpn/scan_linux.go":
		return true
	}
	return false
}

func resolvedCall(fun ast.Expr, info *types.Info) (string, string) {
	switch v := fun.(type) {
	case *ast.Ident:
		if obj := info.Uses[v]; obj != nil {
			return obj.Name(), objectPackage(obj)
		}
	case *ast.SelectorExpr:
		return resolvedSelector(v, info)
	}
	return "", ""
}

func resolvedSelector(sel *ast.SelectorExpr, info *types.Info) (string, string) {
	if selection := info.Selections[sel]; selection != nil {
		return selection.Obj().Name(), objectPackage(selection.Obj())
	}
	if obj := info.Uses[sel.Sel]; obj != nil {
		return obj.Name(), objectPackage(obj)
	}
	return "", ""
}

func objectPackage(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	return obj.Pkg().Path()
}

// syntacticWrite is the name-based second layer. It catches netlink route
// mutators, aliased imports, d.routes.Apply, and daemon writers even when
// type information is missing.
func syntacticWrite(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		if syntacticName(v.Name, "") {
			return v.Name
		}
	case *ast.SelectorExpr:
		recv := ""
		switch x := v.X.(type) {
		case *ast.Ident:
			recv = x.Name
		case *ast.SelectorExpr:
			recv = x.Sel.Name
		}
		if syntacticName(v.Sel.Name, recv) {
			return v.Sel.Name
		}
	}
	return ""
}

func syntacticName(name, recv string) bool {
	switch name {
	case "RouteAdd", "RouteDel", "RouteReplace", "RouteChange",
		"ReconcilePlan", "DropRemoved", "DropDefaults",
		"InstallDesktopDefault", "DeleteDesktopDefault", "RestoreSavedDefault",
		"RaiseDefaultMetric", "RefreshLinkGateway", "RetargetOwnedDefault", "EnsureHostDefault",
		"applyRoutePlan", "reconcileServerRoutes", "applyDesktopRoutes", "applyIPv6",
		"applyRemovedInterfaceRoutes", "dropRemovedInterfaceRoutes", "keepPrimaryPreferred",
		"restoreDesktopDefaults", "retargetLeaseGateway", "installDesktopRoute":
		return true
	case "Apply", "Reconcile":
		return strings.Contains(strings.ToLower(recv), "route")
	}
	return false
}

func qualified(pkgPath, name string) string {
	if pkgPath == "" {
		return name
	}
	return pkgPath + "." + name
}

func parentMap(file *ast.File) map[ast.Node]ast.Node {
	parents := map[ast.Node]ast.Node{}
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			return true
		}
		if len(stack) > 0 {
			parents[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		return true
	})
	return parents
}

func isCallFun(parents map[ast.Node]ast.Node, n ast.Node) bool {
	call, ok := parents[n].(*ast.CallExpr)
	return ok && call.Fun == n
}

func isFuncName(parents map[ast.Node]ast.Node, n ast.Node) bool {
	fn, ok := parents[n].(*ast.FuncDecl)
	ident, isIdent := n.(*ast.Ident)
	return ok && isIdent && fn.Name == ident
}

func isSelectorSel(parents map[ast.Node]ast.Node, n ast.Node) bool {
	sel, ok := parents[n].(*ast.SelectorExpr)
	ident, isIdent := n.(*ast.Ident)
	return ok && isIdent && sel.Sel == ident
}

func parsePackageFiles(t *testing.T, fset *token.FileSet, dir string) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		ok, err := build.Default.MatchFile(dir, name)
		if err != nil || !ok {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files = append(files, file)
	}
	return files
}

func packageDirs(t *testing.T, root string) []string {
	t.Helper()
	var dirs []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		base := info.Name()
		if base == ".git" || base == "vendor" || base == "desktop" || base == "android" || base == "site" || base == "testdata" || base == "_build" || strings.HasPrefix(base, ".") {
			return filepath.SkipDir
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
				dirs = append(dirs, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

func relPath(t *testing.T, root string, fset *token.FileSet, file *ast.File) string {
	t.Helper()
	pos := fset.Position(file.Pos())
	rel, err := filepath.Rel(root, pos.Filename)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

func TestRouteGuardBypassDetectsInjectedWrites(t *testing.T) {
	root := moduleRoot(t)
	dir := filepath.Join(root, ".bypass-selftest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	src := `package bypassselftest

import (
	nl2 "github.com/vishvananda/netlink"
	"github.com/MatanBoo/netshift/internal/route"
)

type stub struct{ routes route.Manager }

func (d *stub) dropRemovedInterfaceRoutes([]string) {}

func violate(d *stub) {
	_ = nl2.RouteAdd(nil)
	_ = nl2.RouteDel(nil)
	_ = nl2.RouteReplace(nil)
	_ = d.routes.Apply()
	_ = d.routes.Reconcile()
	d.dropRemovedInterfaceRoutes(nil)
	del := nl2.RouteDel
	apply := d.routes.Apply
	_, _ = del, apply
}
`
	path := filepath.Join(dir, "violate.go")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	var typeErrs []string
	conf := types.Config{
		Importer: importer.ForCompiler(fset, "source", nil),
		Error:    func(err error) { typeErrs = append(typeErrs, err.Error()) },
	}
	if _, err := conf.Check("github.com/MatanBoo/netshift/bypassselftest", fset, []*ast.File{file}, info); err != nil && len(typeErrs) == 0 {
		typeErrs = append(typeErrs, err.Error())
	}
	if len(typeErrs) > 0 {
		t.Fatalf("self-test type-check: %s", strings.Join(typeErrs, "; "))
	}
	hits := strings.Join(routeWriteHits("bypassselftest/violate.go", file, info), "\n")
	for _, want := range []string{"RouteAdd", "RouteDel", "RouteReplace", "Apply", "Reconcile", "dropRemovedInterfaceRoutes"} {
		if !strings.Contains(hits, want) {
			t.Errorf("injected %s was not detected:\n%s", want, hits)
		}
	}
	// Function values must be reported, not only calls.
	if strings.Count(hits, "RouteDel") < 2 || strings.Count(hits, "Apply") < 2 {
		t.Errorf("function values of RouteDel and Apply were not detected:\n%s", hits)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
