package architecture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	repo    = "github.com/TokenDanceLab/AgentHub/"
	engine  = repo + "engine/"
	domain  = engine + "internal/domain"
	proc    = engine + "internal/proc"
	harness = engine + "internal/harness"
	sqlite  = "modernc.org/sqlite"
	acp     = "github.com/coder/acp-go-sdk"
)

// Exact non-stdlib edges. The composition root and proc have family rules below.
var packages = map[string][]string{
	"internal/domain":       nil,
	"internal/store":        {domain, sqlite, sqlite + "/lib", "golang.org/x/sys/windows", "golang.org/x/sys/unix"},
	"internal/reconcile":    {domain},
	"internal/proc":         {domain, repo + "pkg/winjob"},
	"internal/harness":      {domain, proc},
	"internal/harness/acp":  {domain, proc, harness, repo + "pkg/pathguard", acp},
	"internal/harness/cli":  {domain, proc, harness},
	"internal/harness/rpc":  {domain, proc, harness},
	"internal/adapter/git":  {domain, proc, repo + "pkg/worktree", repo + "pkg/pathguard"},
	"internal/workspace":    {domain, repo + "pkg/pathguard"},
	"internal/eventbus":     {domain},
	"internal/server":       {domain},
	"internal/mcp":          {domain},
	"internal/skills":       {domain, repo + "pkg/pathguard"},
	"internal/mcpclient":    {domain, proc},
	"internal/app":          {domain, proc, harness, engine + "internal/eventbus", engine + "internal/skills", engine + "internal/mcpclient"},
	"embedded":              {domain, proc, harness, harness + "/acp", harness + "/cli", engine + "internal/app", engine + "internal/adapter/git", engine + "internal/workspace", engine + "internal/eventbus", engine + "internal/reconcile", engine + "internal/server", engine + "internal/store"},
	"cmd/agenthub":          {engine + "embedded"},
	"internal/architecture": nil,
}

func banned(dep string) bool {
	first, _, _ := strings.Cut(strings.TrimPrefix(dep, repo), "/")
	return dep == "C" || strings.HasPrefix(dep, repo) && (first == "server" || first == "daemon" || first == "desktop")
}

// Check the toolchain source tree without filtering files by the host GOOS.
func standard(dep string) bool {
	first, _, _ := strings.Cut(dep, "/")
	if dep == "." || !fs.ValidPath(dep) || strings.ContainsAny(dep, "\\:") || strings.Contains(first, ".") || first == "vendor" || first == "cmd" {
		return false
	}
	info, err := os.Stat(filepath.Join(runtime.GOROOT(), "src", dep))
	return err == nil && info.IsDir()
}

func allowed(dir, dep string, test, external bool) bool {
	edges, known := packages[dir]
	if !known {
		return false
	}
	if external && dep == engine+dir || slices.Contains(edges, dep) {
		return true
	}
	if dir == "cmd/agenthub" && strings.HasPrefix(dep, engine+"internal/") {
		_, ok := packages[strings.TrimPrefix(dep, engine)]
		return ok
	}
	if dir == "internal/proc" && strings.HasPrefix(dep, "golang.org/x/sys/") {
		return true
	}
	if !standard(dep) {
		return false
	}
	switch dir {
	case "internal/domain":
		switch dep {
		case "bytes", "cmp", "context", "crypto", "crypto/hmac", "crypto/rand", "crypto/sha256", "crypto/sha512", "crypto/subtle", "errors", "fmt", "io", "maps", "math", "math/big", "math/bits", "slices", "sort", "strconv", "strings", "sync", "sync/atomic", "time", "unicode", "unicode/utf8":
			return true
		case "testing":
			return test
		default:
			return strings.HasPrefix(dep, "encoding/")
		}
	case "internal/reconcile":
		return dep != "os/exec"
	}
	return true
}

func inspect(filename, rel string, shared bool) []string {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, filename, nil, parser.ImportsOnly)
	if err != nil {
		return []string{err.Error()}
	}
	dir := path.Dir(rel)
	test := strings.HasSuffix(rel, "_test.go")
	external := test && strings.HasSuffix(file.Name.Name, "_test")
	var problems []string
	if _, ok := packages[dir]; !shared && !ok {
		problems = append(problems, rel+":1: unknown engine package")
	}
	for _, spec := range file.Imports {
		dep, err := strconv.Unquote(spec.Path.Value)
		if err != nil || banned(dep) || (!shared && !allowed(dir, dep, test, external)) {
			line := set.PositionFor(spec.Path.Pos(), false).Line
			problems = append(problems, fmt.Sprintf("%s:%d: forbidden import %q in %s", rel, line, dep, dir))
		}
	}
	return problems
}

func scan(root string, shared bool) []string {
	var problems []string
	seen := map[string]bool{}
	if !shared {
		seen["internal/domain"] = false
		seen["internal/store"] = false
		seen["internal/reconcile"] = false
		seen["internal/proc"] = false
		seen["internal/harness"] = false
		seen["internal/harness/acp"] = false
		seen["internal/harness/cli"] = false
		seen["internal/adapter/git"] = false
		seen["internal/workspace"] = false
		seen["internal/eventbus"] = false
		seen["internal/server"] = false
		seen["internal/mcp"] = false
		seen["internal/skills"] = false
		seen["internal/mcpclient"] = false
		seen["internal/architecture"] = false
		seen["cmd/agenthub"] = false
	}
	err := filepath.WalkDir(root, func(filename string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if shared || rel == "." || rel == "internal" {
				return nil
			}
			switch rel {
			case "cmd":
				seen["cmd/agenthub"] = false
			case "internal/adapter":
				seen["internal/adapter/git"] = false
			default:
				if rel == "internal/server/ui" || strings.HasPrefix(rel, "internal/server/ui/") {
					return nil
				}
				if _, ok := packages[rel]; !ok {
					problems = append(problems, rel+":1: unknown engine directory")
				} else {
					seen[rel] = false
				}
			}
			return nil
		}
		if d.Name() == "go.mod" && rel != "go.mod" {
			problems = append(problems, rel+":1: nested module")
		}
		if strings.HasSuffix(rel, ".go") {
			seen[path.Dir(rel)] = true
			problems = append(problems, inspect(filename, rel, shared)...)
		}
		return nil
	})
	if err != nil {
		problems = append(problems, err.Error())
	}
	for dir, found := range seen {
		if !found {
			problems = append(problems, dir+":1: missing package or no Go files")
		}
	}
	return problems
}

func TestImports(t *testing.T) {
	for _, problem := range scan("../..", false) {
		t.Error(problem)
	}
	for _, name := range []string{"pathguard", "worktree", "winjob"} {
		root := filepath.Join("../../../pkg", name)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		for _, problem := range scan(root, true) {
			t.Errorf("pkg/%s/%s", name, problem)
		}
	}
}

func TestDependencyClosure(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-test", "-json", "./...")
	cmd.Dir = "../.."
	// Always evaluate the pure-Go production closure even when invoked under `CGO_ENABLED=1 go test -race`.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, &stderr)
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	count := 0
	for {
		var pkg struct {
			ImportPath        string
			Imports, CgoFiles []string
			Error             *struct{ Err string }
			Incomplete        bool
		}
		err := dec.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if pkg.ImportPath == "" || pkg.Incomplete || pkg.Error != nil {
			t.Fatalf("invalid go list package %q: %v", pkg.ImportPath, pkg.Error)
		}
		count++
		if len(pkg.CgoFiles) > 0 {
			t.Errorf("%s: forbidden import C in %v", pkg.ImportPath, pkg.CgoFiles)
		}
		for _, dep := range append(pkg.Imports, pkg.ImportPath) {
			name, _, _ := strings.Cut(dep, " ")
			if banned(name) {
				t.Errorf("%s: forbidden dependency %q", pkg.ImportPath, dep)
			}
		}
	}
	if count == 0 {
		t.Fatal("go list returned an empty dependency closure")
	}
}

func TestGuardFixtures(t *testing.T) {
	write := func(root, file, src string) {
		t.Helper()
		filename := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	fixture := func() string {
		t.Helper()
		root := t.TempDir()
		write(root, "internal/architecture/doc.go", "package architecture")
		write(root, "internal/proc/doc.go", "package proc")
		write(root, "internal/harness/doc.go", "package harness")
		write(root, "internal/harness/acp/a.go", fmt.Sprintf("package acp\nimport %q", acp))
		write(root, "internal/harness/cli/doc.go", "package cli")
		write(root, "internal/adapter/git/doc.go", "package gitadapter")
		write(root, "internal/workspace/doc.go", "package workspace")
		write(root, "internal/eventbus/doc.go", "package eventbus")
		write(root, "internal/server/doc.go", "package server")
		write(root, "internal/mcp/doc.go", fmt.Sprintf("package mcp\nimport %q", domain))
		write(root, "internal/skills/doc.go", fmt.Sprintf("package skills\nimport (\n%q\n%q\n)", domain, repo+"pkg/pathguard"))
		write(root, "internal/mcpclient/doc.go", fmt.Sprintf("package mcpclient\nimport (\n%q\n_ %q\n)", domain, proc))
		write(root, "internal/reconcile/doc.go", fmt.Sprintf("package reconcile\nimport %q", domain))
		write(root, "internal/domain/id.go", "package domain\nimport \"crypto/rand\"")
		write(root, "internal/domain/id_test.go", fmt.Sprintf("package domain_test\nimport (\n%q\n\"testing\"\n)", domain))
		write(root, "internal/store/db.go", fmt.Sprintf("package store\nimport _ %q", sqlite))
		write(root, "cmd/agenthub/main.go", fmt.Sprintf("package main\nimport %q", engine+"internal/store"))
		return root
	}
	if got := scan(fixture(), false); len(got) > 0 {
		t.Fatalf("compliant tree: %v", got)
	}
	for _, tc := range []struct{ name, file, dep string }{
		{"daemon", "internal/store/d_linux.go", repo + "daemon/internal/run"},
		{"server", "internal/store/s_test.go", repo + "server"},
		{"desktop", "cmd/agenthub/d.go", repo + "desktop/embedded"},
		{"domain-store", "internal/domain/d.go", engine + "internal/store"},
		{"domain-exec", "internal/domain/d_test.go", "os/exec"},
		{"domain-network", "internal/domain/d.go", "net/http"},
		{"domain-tls", "internal/domain/t.go", "crypto/tls"},
		{"domain-testing", "internal/domain/d.go", "testing"},
		{"reconcile-store", "internal/reconcile/r.go", engine + "internal/store"},
		{"reconcile-exec", "internal/reconcile/r.go", "os/exec"},
		{"sqlite", "internal/proc/p.go", sqlite},
		{"sdk", "internal/harness/cli/c.go", acp},
		{"driver", "internal/harness/rpc/r.go", harness + "/cli"},
		{"server-adapter", "internal/server/s.go", engine + "internal/adapter/git"},
		{"app-git-adapter", "internal/app/a.go", engine + "internal/adapter/git"},
		{"app-acp-driver", "internal/app/a.go", harness + "/acp"},
		{"workspace-git", "internal/workspace/w.go", engine + "internal/adapter/git"},
		{"mcp-store", "internal/mcp/m.go", engine + "internal/store"},
		{"skills-store", "internal/skills/s.go", engine + "internal/store"},
		{"skills-proc", "internal/skills/s.go", engine + "internal/proc"},
		{"mcpclient-store", "internal/mcpclient/m.go", engine + "internal/store"},
		{"mcpclient-sqlite", "internal/mcpclient/m.go", sqlite},
		{"app-store", "internal/app/a.go", engine + "internal/store"},
		{"direct-pkg", "cmd/agenthub/main.go", repo + "pkg/pathguard"},
		{"cgo", "internal/architecture/c.go", "C"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture()
			pkg := path.Base(path.Dir(tc.file))
			if pkg == "agenthub" {
				pkg = "main"
			}
			alias := "_"
			if strings.HasSuffix(tc.file, "_test.go") {
				pkg += "_test"
				alias = "alias"
			}
			write(root, tc.file, fmt.Sprintf("//go:build ignore\n\npackage %s\nimport %s %q", pkg, alias, tc.dep))
			want := fmt.Sprintf("%s:4: forbidden import %q", tc.file, tc.dep)
			if got := scan(root, false); len(got) != 1 || !strings.Contains(got[0], want) {
				t.Fatalf("want %s, got %v", want, got)
			}
		})
	}
	for _, tc := range []struct{ file, want string }{
		{"internal/unknown/u.go", "unknown engine package"},
		{"internal/store/go.mod", "nested module"},
		{"internal/harness/rpc/README.md", "missing package or no Go files"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			root := fixture()
			write(root, tc.file, "package fixture")
			where := tc.file
			if strings.HasSuffix(where, ".md") {
				where = path.Dir(where)
			}
			want := where + ":1: " + tc.want
			if got := scan(root, false); !slices.Contains(got, want) {
				t.Fatalf("want %s, got %v", want, got)
			}
		})
	}
}
