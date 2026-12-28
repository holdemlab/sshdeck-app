package repocheck_test

// The update check at start: what only the text of the files can tell.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// reached is the source of a function of the file and of the functions of the
// file that it calls.
func reached(t *testing.T, path, name string) string {
	t.Helper()
	src := read(t, path)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string]*ast.FuncDecl{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok {
			funcs[fn.Name.Name] = fn
		}
	}
	var out strings.Builder
	seen := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		fn := funcs[name]
		if fn == nil || seen[name] {
			return
		}
		seen[name] = true
		out.WriteString(src[fset.Position(fn.Pos()).Offset:fset.Position(fn.End()).Offset] + "\n")
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				switch f := call.Fun.(type) {
				case *ast.Ident:
					visit(f.Name)
				case *ast.SelectorExpr:
					if x, ok := f.X.(*ast.Ident); ok && x.Name == "s" {
						visit(f.Sel.Name)
					}
				}
			}
			return true
		})
	}
	visit(name)
	return code(out.String())
}

// desktop.go is only compiled by the suite: these pins say that the tray is
// rebuilt and marked, and that the item asks the page.
func TestUpdateCheckWiring(t *testing.T) {
	t.Parallel()
	d := code(read(t, "desktop.go"))
	contains(t, "desktop.go", d, "desktop.UpdateLabels(", "desktop.IconBadgePNG(", "desktop.IconPNG(",
		"SetEnabled(false)", "SetMenu(", "SetTooltip(", "Event.Emit(desktop.UpdateEvent")
	matches(t, "desktop.go", d, `func \(s \*shell\) update\(`)
	// Changing the icon of a tray that never got onto D-Bus ends the app.
	update := reached(t, "desktop.go", "update")
	contains(t, "desktop.go, update", update, "SetIcon(", "desktop.TrayItemRegistered(", `"linux"`, "SetMenu(")
	// a tray host that comes later still shows the marked icon
	lacks(t, "desktop.go, update", update, "desktop.TrayReachable(")
	contains(t, "desktop.go, attach", reached(t, "desktop.go", "attach"), "desktop.TrayReachable(")

	matches(t, "main.go", code(read(t, "main.go")), `OnUpdate:\s*sh\.update\b`)
	matches(t, "desktop_stub.go", code(read(t, "desktop_stub.go")), `func \([^)]*\*shell\) update\(`)
	contains(t, "internal/desktop/desktop.go", code(read(t, "internal/desktop/desktop.go")), `"sshdeck:update"`)
	contains(t, "api.js", read(t, "frontend/src/api.js"), "'sshdeck:update'")
	contains(t, "controller.js", read(t, "frontend/src/controller.js"), "api.onUpdate(")
	// the server build, which the browser tests run, never asks GitHub
	lacks(t, "dialogs_server.go", read(t, "dialogs_server.go"), "selfupdate")
}

func TestReadmeUpdateCheck(t *testing.T) {
	t.Parallel()
	readme := read(t, "README.md")
	section := func(name string) string {
		_, s, found := strings.Cut(readme, "\n## "+name+"\n")
		if !found {
			t.Fatalf("README.md has no section %q", name)
		}
		s, _, _ = strings.Cut(s, "\n## ")
		return strings.Join(strings.Fields(s), " ")
	}
	updates := section("Updates")
	contains(t, "README.md, Updates", updates, "once when it starts", `"Check for updates when sshdeck starts"`,
		"Settings, General")
	lacks(t, "README.md, Updates", updates, "Nothing is checked in the background")
	contains(t, "README.md, Desktop integration", section("Desktop integration"), "Update…", "mark")
}
