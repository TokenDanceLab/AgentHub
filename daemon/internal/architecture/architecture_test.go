// Package architecture contains repository-level import boundary tests for
// daemon. The tests are self-correcting: every failure names the offending
// file/import and the exact move or interface to use instead.
package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/TokenDanceLab/AgentHub/daemon"

// edgeRoot locates daemon from this test file (daemon/internal/architecture).
func edgeRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate architecture test source; FIX: keep this file at daemon/internal/architecture/architecture_test.go")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// parseGoFile parses file metadata. Comment-only mentions (documentation or
// history) never trip the guards because only the AST is inspected.
func parseGoFile(file string) (*ast.File, error) {
	return parser.ParseFile(token.NewFileSet(), file, nil, 0)
}

func importsOf(parsed *ast.File) []string {
	paths := make([]string, 0, len(parsed.Imports))
	for _, spec := range parsed.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		paths = append(paths, path)
	}
	return paths
}

// importMatches reports whether imported is pkg or a subpackage of pkg.
func importMatches(imported, pkg string) bool {
	return imported == pkg || strings.HasPrefix(imported, pkg+"/")
}

// localImport returns the module-relative path (e.g. "internal/store") for a
// local import, or "" for a third-party/stdlib import.
func localImport(imported string) string {
	prefix := modulePath + "/"
	if !strings.HasPrefix(imported, prefix) {
		return ""
	}
	return strings.TrimPrefix(imported, prefix)
}

func relImport(imported string) string {
	if local := localImport(imported); local != "" {
		return local
	}
	return imported
}

func relFile(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

// goFiles returns the .go files directly inside dir. When includeTests is
// false _test.go files are skipped.
func goFiles(dir string, includeTests bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if !includeTests && strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(files)
	return files
}

// scanPackageImports returns one violation line for every forbidden import in
// pkgDir. A package with no Go files yields a violation so a renamed or deleted
// package cannot silently disable its guard.
func scanPackageImports(root, pkgDir string, forbidden []string, hint func(file, imported string) string) []string {
	dir := filepath.Join(root, filepath.FromSlash(pkgDir))
	files := goFiles(dir, true) // include tests: test code must respect the same boundary
	if len(files) == 0 {
		return []string{pkgDir + " contains no Go files\n  FIX: if this package was renamed or removed, update the ownership map in daemon/internal/architecture/architecture_test.go (TestOneWayLayering/TestPurePackagesStayPure) to match its new home; otherwise restore the package source."}
	}
	var violations []string
	for _, file := range files {
		parsed, err := parseGoFile(file)
		if err != nil {
			violations = append(violations, relFile(root, file)+": parse failed: "+err.Error()+"\n  FIX: repair the Go syntax in this file before running the architecture guard")
			continue
		}
		for _, imported := range importsOf(parsed) {
			for _, banned := range forbidden {
				if !importMatches(imported, banned) {
					continue
				}
				rel := relFile(root, file)
				violations = append(violations, rel+" imports forbidden package \""+imported+"\" (package "+pkgDir+")\n  FIX: "+hint(rel, imported))
			}
		}
	}
	return violations
}

// ── 1. One-way layering ─────────────────────────────────────────────────────

// lowerLayers must never depend upward on internal/api, internal/httpserver,
// or the public embedded facade.
var lowerLayers = []string{
	"internal/surfacing",
	"internal/mcpconfig",
	"internal/store",
	"internal/events",
	"internal/worktree",
	"internal/errcode",
	"internal/security",
	"internal/permission",
	"internal/orchestration",
}

func layeringForbidden() []string {
	return []string{
		modulePath + "/internal/api",
		modulePath + "/internal/httpserver",
		modulePath + "/embedded",
	}
}

// scanLayering enforces that lower layers, adapters (root and every
// subpackage), and lifecycle do not import api/httpserver/embedded.
func scanLayering(root string) []string {
	forbidden := layeringForbidden()
	var violations []string

	for _, pkg := range lowerLayers {
		pkg := pkg
		violations = append(violations, scanPackageImports(root, pkg, forbidden, func(file, imported string) string {
			return "this layer is a lower-level package and must not depend upward on " + relImport(imported) + ". " +
				"Move the HTTP/handler logic that needs " + pkg + " into internal/api or internal/httpserver (the composition root). " +
				"If " + pkg + " needs a callback into that layer, declare a narrow interface in " + pkg + " and inject the implementation from cmd/agenthub-daemon, embedded, or internal/httpserver; " +
				"never make " + pkg + " import the layer that wires it."
		})...)
	}

	adaptersHint := func(pkg string) func(file, imported string) string {
		return func(file, imported string) string {
			return "adapters implement agent runtimes and must stay independent of " + relImport(imported) + ". " +
				"Move the HTTP/API-facing glue that references " + pkg + " into internal/lifecycle or internal/httpserver, " +
				"and have it talk to " + pkg + " only through internal/orchestration contracts (AgentAdapter, EventEmitter, SubAgentSpawner, ...)."
		}
	}

	violations = append(violations, scanPackageImports(root, "internal/adapters", forbidden, adaptersHint("internal/adapters"))...)

	adaptersRoot := filepath.Join(root, "internal", "adapters")
	entries, err := os.ReadDir(adaptersRoot)
	if err != nil {
		violations = append(violations, "internal/adapters is unreadable: "+err.Error()+"\n  FIX: keep the adapters root package at daemon/internal/adapters so the layering guard can inspect its subpackages")
	} else {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" {
				continue
			}
			dir := filepath.Join(adaptersRoot, name)
			if len(goFiles(dir, true)) == 0 {
				continue // asset-only directory
			}
			pkg := "internal/adapters/" + name
			violations = append(violations, scanPackageImports(root, pkg, forbidden, adaptersHint(pkg))...)
		}
	}

	violations = append(violations, scanPackageImports(root, "internal/lifecycle", forbidden, func(file, imported string) string {
		return "lifecycle executes runs and must not import " + relImport(imported) + ". " +
			"Move HTTP handlers into internal/api / internal/httpserver; lifecycle should accept an orchestration.EventEmitter or a small port interface " +
			"and let the composition root (internal/httpserver or cmd/agenthub-daemon) wire it. " +
			"To expose lifecycle state to the API, persist it through internal/store or expose an exported lifecycle method that internal/api calls."
	})...)

	return violations
}

// ── 2. Pure packages stay pure ──────────────────────────────────────────────

// purePackageRules encodes only invariants the current tree genuinely holds
// (verified against the real import graph):
//   - internal/worktree imports stdlib + internal/security only; it forbids
//     internal/store, internal/httpserver, internal/api, and net/http.
//   - internal/errcode intentionally imports net/http for HTTP status constants
//     and Write(http.ResponseWriter); it forbids internal/store,
//     internal/httpserver, and internal/api.
//   - internal/orchestration intentionally imports internal/store because the
//     AgentAdapter/SubAgentSpawner signatures carry store.Run; it forbids
//     internal/httpserver, internal/api, and net/http.
type purePackageRule struct {
	dir       string
	forbidden []string
	note      string
}

var purePackageRules = []purePackageRule{
	{
		dir:       "internal/mcpconfig",
		forbidden: []string{modulePath + "/internal/store", "net/http"},
		note:      "mcpconfig loads and merges MCP configuration. Keep Hub HTTP sync in internal/hub and persistence outside this package",
	},
	{
		dir: "internal/worktree",
		forbidden: []string{
			modulePath + "/internal/store",
			modulePath + "/internal/httpserver",
			modulePath + "/internal/api",
			"net/http",
		},
		note: "worktree manages git worktrees through the git CLI and must stay free of persistence, HTTP, and API dependencies",
	},
	{
		dir: "internal/errcode",
		forbidden: []string{
			modulePath + "/internal/store",
			modulePath + "/internal/httpserver",
			modulePath + "/internal/api",
		},
		note: "errcode owns error codes and the standard response envelope; net/http is intentionally allowed for status constants and ResponseWriter, but it must not reach into persistence, server, or API layers",
	},
	{
		dir: "internal/orchestration",
		forbidden: []string{
			modulePath + "/internal/httpserver",
			modulePath + "/internal/api",
			"net/http",
		},
		note: "orchestration holds neutral adapter contracts; internal/store is intentionally allowed for store.Run in ParseStream/SpawnSubAgent signatures, but HTTP transport and server/API layers are forbidden",
	},
}

func scanPurePackages(root string) []string {
	var violations []string
	for _, rule := range purePackageRules {
		rule := rule
		violations = append(violations, scanPackageImports(root, rule.dir, rule.forbidden, func(file, imported string) string {
			return rule.note + ". Remove the " + relImport(imported) + " import from " + file + ": " +
				"move transport/HTTP code into internal/api or internal/httpserver, " +
				"persist through an interface passed in from the composition root instead of importing internal/store directly, " +
				"and keep " + rule.dir + " depending only on neutral stdlib/contracts. " +
				"Pure package rule: forbidden = " + strings.Join(rule.forbidden, ", ") + "."
		})...)
	}
	return violations
}

// ── 3. No resurrection of deleted prototype bloat ──────────────────────────

// productionGoFiles walks root and returns every non-test .go file, skipping
// hidden/underscore directories, testdata, and vendor.
func productionGoFiles(root string) []string {
	files := make([]string, 0, 128)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") && !strings.HasSuffix(d.Name(), "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files
}

func scanDeletedPrototypeBloat(root string) []string {
	routerImport := modulePath + "/internal/router"
	const retired = "internal/adapters/orchestrator"
	const fix = "\n  FIX: use internal/adapters/acp profiles or the direct HTTP SDK adapters."
	prodFiles := productionGoFiles(root)
	if len(prodFiles) == 0 {
		return []string{"no production Go files found under " + root + "\n  FIX: run this guard from daemon/internal/architecture/architecture_test.go so the module root is discovered correctly"}
	}

	var violations []string
	for _, file := range prodFiles {
		rel := relFile(root, file)
		base := filepath.Base(file)
		if strings.HasPrefix(base, "sdk_fixture_mapper") || strings.HasPrefix(base, "agentspec_fixture") {
			violations = append(violations, rel+" restores the retired SDK fixture mapper"+fix)
		}
		if importMatches(rel, retired) || strings.HasPrefix(base, "claude_code") || strings.HasPrefix(base, "parser_ndjson") {
			violations = append(violations, rel+" restores a deleted adapter"+fix)
		}
		parsed, err := parseGoFile(file)
		if err != nil {
			violations = append(violations, rel+": parse failed: "+err.Error()+"\n  FIX: repair the Go syntax in this file before running the architecture guard")
			continue
		}

		for _, imported := range importsOf(parsed) {
			if importMatches(localImport(imported), retired) {
				violations = append(violations, rel+" imports "+imported+fix)
			}
			if importMatches(imported, routerImport) {
				violations = append(violations, rel+" imports deleted package \""+routerImport+"\"\n  FIX: internal/router was removed together with the prototype runtime (commit ecb4e56e0). "+
					"Do not recreate it. Put request/event classification in the owning domain package (internal/edgehttp for HTTP route helpers, internal/lifecycle for run control, internal/events for event families) "+
					"and update this guard only if a legitimate replacement package is introduced.")
			}
		}

		ast.Inspect(parsed, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.Ident:
				switch n.Name {
				case "MapSDKFixtureStream", "DecodeSDKFixtureStream", "SDKFixtureEvent", "SDKFixtureStream", "AgentSpecV1ToSDKFixtureStream", "CompileAgentSpecV1ToRuntimeInvocationFixture":
					violations = append(violations, rel+" references retired SDK fixture symbol "+n.Name+fix)
				case "ClaudeCodeAdapter", "NewClaudeCodeAdapter", "NDJSONStreamParser", "NewNDJSONStreamParser", "NewOrchestratorAdapter":
					violations = append(violations, rel+" references deleted adapter symbol "+n.Name+fix)
				case "FileStore":
					violations = append(violations, rel+" references or defines removed prototype symbol FileStore\n  FIX: the file-backed FileStore was deleted in commit ecb4e56e0. Persist through internal/store.Repository instead: "+
						"store.New() for the in-memory repository or store.NewSQLite(path) for durable storage. Keep test doubles in *_test.go files or github.com/TokenDanceLab/AgentHub/pkg/testkit; do not reintroduce FileStore in production code.")
				case "AGENTHUB_DEMO_SEED":
					violations = append(violations, rel+" references or defines removed demo-seed switch AGENTHUB_DEMO_SEED\n  FIX: demo seeding was deleted in commit ecb4e56e0. Seed synthetic data only from *_test.go fixtures using store.New()/testkit; "+
						"production code must never honor AGENTHUB_DEMO_SEED or similar demo switches.")
				}
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(n.Value)
				if err != nil {
					return true
				}
				if strings.Contains(value, "AGENTHUB_DEMO_SEED") {
					violations = append(violations, rel+" contains removed demo-seed string literal "+strconv.Quote(value)+"\n  FIX: demo seeding was deleted in commit ecb4e56e0. Seed synthetic data in *_test.go fixtures (store.New()/testkit); "+
						"remove the production env flag and the code path it gated.")
				}
			}
			return true
		})
	}
	return violations
}

// ── 4. Public embedded facade boundary ─────────────────────────────────────

// scanEmbeddedFacade enforces that outside internal/ and cmd/ the only package
// with production code is embedded. External modules such as desktop may
// depend on embedded (the public facade) and nothing else from daemon.
func scanEmbeddedFacade(root string) []string {
	var violations []string

	if len(goFiles(filepath.Join(root, "embedded"), false)) == 0 {
		violations = append(violations, "embedded facade has no production Go files\n  FIX: keep the public embedded entrypoint at daemon/embedded/embedded.go so external hosts (desktop) can embed Edge in-process")
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return append(violations, "cannot read daemon root "+root+": "+err.Error()+"\n  FIX: run the guard with the repository intact")
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == "internal" || name == "cmd" || name == "embedded" {
			continue
		}
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" {
			continue
		}
		dir := filepath.Join(root, name)
		for _, file := range goFiles(dir, false) {
			violations = append(violations, relFile(root, file)+" defines production code in public package \""+name+"\" outside internal/, cmd/, and embedded/\n  FIX: embedded is the only allowed non-cmd public facade package. "+
				"Move implementation packages under daemon/internal/<name>/; move binary entrypoints under daemon/cmd/<binary>/. "+
				"External modules (desktop, etc.) must import only github.com/TokenDanceLab/AgentHub/daemon/embedded, never internal details.")
		}
	}
	return violations
}

func reportViolations(t *testing.T, violations []string) {
	t.Helper()
	if len(violations) == 0 {
		return
	}
	t.Errorf("%d architecture violation(s) — each includes a concrete FIX:\n- %s", len(violations), strings.Join(violations, "\n- "))
}

func TestOneWayLayering(t *testing.T) {
	reportViolations(t, scanLayering(edgeRoot(t)))
}

func TestPurePackagesStayPure(t *testing.T) {
	reportViolations(t, scanPurePackages(edgeRoot(t)))
}

func TestNoDeletedPrototypeBloat(t *testing.T) {
	reportViolations(t, scanDeletedPrototypeBloat(edgeRoot(t)))
}

func TestEmbeddedIsOnlyPublicFacade(t *testing.T) {
	reportViolations(t, scanEmbeddedFacade(edgeRoot(t)))
}

// ── 5. Self-tests: prove every guard actually fires ────────────────────────

func writeFixture(t *testing.T, root, relPath, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// cleanFixture is a minimal tree that must satisfy all four guards.
func cleanFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "embedded/embedded.go", "package embedded\n")
	for _, pkg := range []string{
		"internal/store", "internal/events", "internal/worktree", "internal/errcode",
		"internal/security", "internal/permission", "internal/orchestration", "internal/lifecycle",
		"internal/surfacing", "internal/mcpconfig",
	} {
		writeFixture(t, root, pkg+"/doc.go", "package "+filepath.Base(pkg)+"\n")
	}
	writeFixture(t, root, "internal/adapters/adapter.go", "package adapters\n")
	writeFixture(t, root, "internal/adapters/sdk/sdk.go", "package sdk\n")
	writeFixture(t, root, "cmd/edge/main.go", "package main\n")
	writeFixture(t, root, "tests/e2e_test.go", "package tests\n")
	return root
}

func assertNoViolations(t *testing.T, label string, violations []string) {
	t.Helper()
	if len(violations) != 0 {
		t.Fatalf("clean fixture unexpectedly tripped %s:\n%s", label, strings.Join(violations, "\n"))
	}
}

func assertViolationMentions(t *testing.T, label string, violations []string, needles ...string) {
	t.Helper()
	if len(violations) == 0 {
		t.Fatalf("%s did not fire on the violating fixture (guard has no protective power)", label)
	}
	joined := strings.Join(violations, "\n")
	for _, needle := range needles {
		if !strings.Contains(joined, needle) {
			t.Errorf("%s violation is missing actionable hint %q:\n%s", label, needle, joined)
		}
	}
}

func TestGuardsAcceptCleanFixture(t *testing.T) {
	root := cleanFixture(t)
	assertNoViolations(t, "layering", scanLayering(root))
	assertNoViolations(t, "pure", scanPurePackages(root))
	assertNoViolations(t, "bloat", scanDeletedPrototypeBloat(root))
	assertNoViolations(t, "facade", scanEmbeddedFacade(root))
}

func TestGuardFiresOnLayeringViolation(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "internal/store/leak.go", "package store\nimport \"github.com/TokenDanceLab/AgentHub/daemon/internal/api\"\nvar _ = api.X\n")
	writeFixture(t, root, "internal/adapters/sdk/leak.go", "package sdk\nimport _ \"github.com/TokenDanceLab/AgentHub/daemon/internal/httpserver\"\n")
	writeFixture(t, root, "internal/lifecycle/leak.go", "package lifecycle\nimport _ \"github.com/TokenDanceLab/AgentHub/daemon/embedded\"\n")
	writeFixture(t, root, "internal/surfacing/leak.go", `package surfacing
import _ "github.com/TokenDanceLab/AgentHub/daemon/internal/api"`)
	writeFixture(t, root, "internal/mcpconfig/leak.go", `package mcpconfig
import _ "github.com/TokenDanceLab/AgentHub/daemon/embedded"`)
	v := scanLayering(root)
	assertViolationMentions(t, "layering", v, "internal/store/leak.go", "internal/api", "FIX:", "internal/adapters/sdk/leak.go", "internal/lifecycle/leak.go", "internal/surfacing/leak.go", "internal/mcpconfig/leak.go")
}

func TestGuardFiresOnImpurePurePackage(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "internal/worktree/leak.go", "package worktree\nimport (\n _ \"net/http\"\n _ \"github.com/TokenDanceLab/AgentHub/daemon/internal/store\"\n)\n")
	writeFixture(t, root, "internal/errcode/leak.go", "package errcode\nimport _ \"github.com/TokenDanceLab/AgentHub/daemon/internal/api\"\n")
	writeFixture(t, root, "internal/orchestration/leak.go", "package orchestration\nimport _ \"net/http\"\n")
	writeFixture(t, root, "internal/mcpconfig/http.go", `package mcpconfig
import _ "net/http"`)
	writeFixture(t, root, "internal/mcpconfig/db.go", `package mcpconfig
import _ "github.com/TokenDanceLab/AgentHub/daemon/internal/store"`)
	v := scanPurePackages(root)
	assertViolationMentions(t, "pure", v, "internal/worktree/leak.go", "net/http", "internal/store", "FIX:", "internal/errcode/leak.go", "internal/orchestration/leak.go", "internal/mcpconfig/http.go", "internal/mcpconfig/db.go")
}

func TestGuardFiresOnDeletedPrototypeBloat(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "internal/store/router_import.go", "package store\nimport _ \"github.com/TokenDanceLab/AgentHub/daemon/internal/router\"\n")
	writeFixture(t, root, "internal/store/typestore.go", "package store\ntype FileStore struct{}\n")
	writeFixture(t, root, "internal/store/seedlit.go", "package store\nconst demoEnv = \"AGENTHUB_DEMO_SEED\"\n")
	v := scanDeletedPrototypeBloat(root)
	assertViolationMentions(t, "bloat", v, "internal/router", "FileStore", "AGENTHUB_DEMO_SEED", "FIX:")
}

func TestGuardFiresOnPublicPackageLeak(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "publicleak/leak.go", "package publicleak\n")
	v := scanEmbeddedFacade(root)
	assertViolationMentions(t, "facade", v, "publicleak/leak.go", "embedded", "FIX:")
}

func TestGuardFiresOnRetiredAdapters(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "internal/adapters/claude/claude_code.go", "package claude")
	writeFixture(t, root, "internal/adapters/parser_ndjson_emit.go", "package adapters")
	writeFixture(t, root, "internal/adapters/orchestrator/dispatch.go", "package orchestrator")
	writeFixture(t, root, "internal/adapters/renamed.go", "package adapters\ntype NDJSONStreamParser struct{}\n")
	writeFixture(t, root, "cmd/edge/import.go", "package main\nimport _ \"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters/orchestrator\"\n")
	assertViolationMentions(t, "retired adapters", scanDeletedPrototypeBloat(root), "claude_code.go", "parser_ndjson_emit.go", "orchestrator/dispatch.go", "NDJSONStreamParser", "cmd/edge/import.go imports", "FIX:")
}

func TestGuardFiresOnRetiredSDKFixtures(t *testing.T) {
	root := cleanFixture(t)
	writeFixture(t, root, "internal/adapters/sdk/sdk_fixture_mapper_test.go", "package sdk")
	assertNoViolations(t, "test-only fixtures", scanDeletedPrototypeBloat(root))
	writeFixture(t, root, "internal/adapters/sdk/sdk_fixture_mapper_map.go", "package sdk")
	writeFixture(t, root, "internal/adapters/sdk/agentspec_fixture.go", "package sdk")
	writeFixture(t, root, "internal/adapters/sdk/renamed.go", "package sdk\ntype SDKFixtureStream struct{}")
	assertViolationMentions(t, "retired SDK fixtures", scanDeletedPrototypeBloat(root), "sdk_fixture_mapper_map.go", "agentspec_fixture.go", "SDKFixtureStream", "FIX:")
}
