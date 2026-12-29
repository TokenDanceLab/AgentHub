// Package architecture checks desktop boundaries across all platform builds.
package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

const (
	edge     = "github.com/TokenDanceLab/AgentHub/daemon"
	hub      = "github.com/TokenDanceLab/AgentHub/server"
	host     = "github.com/TokenDanceLab/AgentHub/desktop/internal/host"
	frontend = "internal/frontend"
)

func under(name, root string) bool {
	return name == root || strings.HasPrefix(name, root+"/")
}

func importFix(file, pkg string) string {
	switch {
	case under(file, frontend) && (under(pkg, host) || under(pkg, edge) || under(pkg, hub)):
		return "keep internal/frontend limited to renderer assets and move service wiring to cmd/agenthub-desktop"
	case under(pkg, edge) && pkg != edge+"/embedded":
		return "use github.com/TokenDanceLab/AgentHub/daemon/embedded and its public Options and Server API"
	case under(pkg, hub):
		return "use the Hub HTTP API through the desktop client instead of linking server packages"
	}
	return ""
}

func literal(expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		value, _ := strconv.Unquote(lit.Value)
		return value
	}
	return ""
}

// Check the executable expression, including filepath.Join and local aliases.
// Mentions in comments, log messages or unrelated arguments are harmless.
func namesSidecar(expr ast.Expr) bool {
	seen := map[*ast.Object]bool{}
	found := false
	var visit func(ast.Node) bool
	visit = func(node ast.Node) bool {
		if found {
			return false
		}
		switch n := node.(type) {
		case *ast.BasicLit:
			name := path.Base(strings.ReplaceAll(literal(n), "\\", "/"))
			found = strings.EqualFold(name, "agenthub-daemon") ||
				strings.EqualFold(name, "agenthub-daemon.exe") ||
				strings.EqualFold(name, "agenthub-edge") ||
				strings.EqualFold(name, "agenthub-edge.exe")
		case *ast.Ident:
			if n.Name == "EdgeSidecarName" {
				found = true
				return false
			}
			if n.Obj != nil && !seen[n.Obj] {
				seen[n.Obj] = true
				switch decl := n.Obj.Decl.(type) {
				case *ast.ValueSpec:
					if len(decl.Values) == 1 {
						ast.Inspect(decl.Values[0], visit)
					}
				case *ast.AssignStmt:
					if len(decl.Rhs) == 1 {
						ast.Inspect(decl.Rhs[0], visit)
					}
				}
			}
		}
		return !found
	}
	ast.Inspect(expr, visit)
	return found
}

func sidecarCommand(call *ast.CallExpr, alias string) bool {
	var method string
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || pkg.Name != alias {
			return false
		}
		method = fn.Sel.Name
	case *ast.Ident:
		if alias != "." {
			return false
		}
		method = fn.Name
	}
	index := 0
	switch method {
	case "CommandContext":
		index = 1
	case "Command":
	default:
		return false
	}
	if len(call.Args) <= index {
		return false
	}
	args := call.Args[index:]
	if len(args) == 2 && literal(args[1]) == "--version" {
		return false
	}
	return namesSidecar(args[0])
}

func inspect(file string, src []byte) []string {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return []string{fmt.Sprintf("%v\n  FIX: repair the Go syntax before checking desktop boundaries", err)}
	}
	var violations []string
	var execAlias string
	for _, spec := range parsed.Imports {
		pkg := literal(spec.Path)
		if fix := importFix(file, pkg); fix != "" {
			violations = append(violations, fmt.Sprintf("%s imports %q\n  FIX: %s", fset.Position(spec.Pos()), pkg, fix))
		}
		if pkg == "os/exec" {
			execAlias = "exec"
			if spec.Name != nil {
				execAlias = spec.Name.Name
			}
		}
	}
	if execAlias != "" && !strings.HasSuffix(file, "_test.go") {
		ast.Inspect(parsed, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok && sidecarCommand(call, execAlias) {
				violations = append(violations, fmt.Sprintf("%s launches agenthub-edge\n  FIX: start Local Edge in process via embedded.Start in internal/host and reserve CLI discovery for --version probes", fset.Position(call.Pos())))
			}
			return true
		})
	}
	return violations
}

func TestDesktopBoundaries(t *testing.T) {
	root := os.DirFS("../..")
	var sawFrontend bool
	err := fs.WalkDir(root, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "vendor" || entry.Name() == "testdata" || file == frontend+"/dist" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") {
			return nil
		}
		src, err := fs.ReadFile(root, file)
		if err != nil {
			return err
		}
		if under(file, frontend) && !strings.HasSuffix(file, "_test.go") {
			sawFrontend = true
		}
		for _, violation := range inspect(file, src) {
			t.Error(violation)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("desktop scan: %v\n  FIX: restore read access to the desktop source tree", err)
	}
	if !sawFrontend {
		t.Fatal("no frontend Go source found\n  FIX: restore internal/frontend or update the guard to its new location")
	}
}

func TestBoundaryFixtures(t *testing.T) {
	const regular = "internal/host/edge.go"
	const assets = "internal/frontend/assets/embed.go"
	for _, tc := range []struct{ name, file, source, want string }{
		{"edge internal", regular, `import "github.com/TokenDanceLab/AgentHub/daemon/internal/httpserver"`, "daemon/embedded"},
		{"edge non-facade", "cmd/main_test.go", `import "github.com/TokenDanceLab/AgentHub/daemon/other"`, "daemon/embedded"},
		{"hub", regular, `import h "github.com/TokenDanceLab/AgentHub/server/api"`, "Hub HTTP API"},
		{"frontend host", assets, `import "github.com/TokenDanceLab/AgentHub/desktop/internal/host"`, "renderer assets"},
		{"frontend edge", assets, `import "github.com/TokenDanceLab/AgentHub/daemon/embedded"`, "renderer assets"},
		{"frontend hub", assets, `import "github.com/TokenDanceLab/AgentHub/server"`, "renderer assets"},
		{"literal", regular, `import "os/exec"; var cmd=exec.Command("agenthub-edge")`, "embedded.Start"},
		{"context", regular, `import p "os/exec"; var cmd=p.CommandContext(ctx,host.EdgeSidecarName, args...)`, "embedded.Start"},
		{"windows path", regular, `import . "os/exec"; var cmd=Command("C:\\apps\\AgentHub-Edge.exe","--addr",addr)`, "embedded.Start"},
		{"local alias", regular, `import "os/exec"; func run(){bin:=filepath.Join(dir,EdgeSidecarName);exec.Command(bin,"--version","serve")}`, "embedded.Start"},
		{"facade", regular, `import "github.com/TokenDanceLab/AgentHub/daemon/embedded"`, ""},
		{"assets", assets, `import "embed" // github.com/TokenDanceLab/AgentHub/server`, ""},
		{"version probes", regular, `import "os/exec"; func probe(){exec.CommandContext(ctx,path,"--version");exec.Command(EdgeSidecarName,"--version")}`, ""},
		{"unrelated command", regular, `import "os/exec"; var cmd=exec.Command("echo","agenthub-edge")`, ""},
		{"test command", "internal/host/probe_test.go", `import "os/exec"; var cmd=exec.Command(EdgeSidecarName)`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := inspect(tc.file, []byte("package fixture\n"+tc.source))
			if tc.want == "" {
				if len(got) > 0 {
					t.Fatalf("clean fixture rejected: %v\n  FIX: narrow the guard to forbidden imports and sidecar launches", got)
				}
			} else if len(got) != 1 || !strings.Contains(got[0], tc.file) || !strings.Contains(got[0], "FIX:") || !strings.Contains(got[0], tc.want) {
				t.Fatalf("expected one violation with %q, got %v\n  FIX: restore detection and an actionable remediation for %s", tc.want, got, tc.name)
			}
		})
	}
}
