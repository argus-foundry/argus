package testenv

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/claudeenv"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestScrub_RemovesEveryDenylistedName(t *testing.T) {
	for _, name := range Names() {
		t.Setenv(name, "contaminated")
	}
	removed := Scrub()
	testutil.Equal(t, len(removed), len(Names()))
	AssertScrubbed(t)
}

func TestScrub_SpareTestOwnedAndUnrelatedVars(t *testing.T) {
	t.Setenv("ARGUS_TEST_HELPER_KEEP", "1")
	t.Setenv("PATH_LIKE_UNRELATED", "1")
	t.Setenv("CODEX_HOME", "/live/codex")
	Scrub()
	testutil.Equal(t, os.Getenv("ARGUS_TEST_HELPER_KEEP"), "1")
	testutil.Equal(t, os.Getenv("PATH_LIKE_UNRELATED"), "1")
	testutil.Equal(t, os.Getenv("CODEX_HOME"), "")
}

func TestScrub_NoopWhenClean(t *testing.T) {
	Scrub()
	testutil.Equal(t, len(Scrub()), 0)
}

func TestScrub_RemovesInheritedGitConfig(t *testing.T) {
	names := []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_KEY_19", "GIT_CONFIG_VALUE_19", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"}
	for _, name := range names {
		t.Setenv(name, "fixture")
	}
	t.Setenv("GIT_TRACE", "fixture-trace")
	removed := Scrub()
	for _, name := range names {
		testutil.Equal(t, slices.Contains(removed, name), true)
		_, exists := os.LookupEnv(name)
		testutil.Equal(t, exists, false)
	}
	testutil.Equal(t, os.Getenv("GIT_TRACE"), "fixture-trace")
}

func TestNames_CoversWorkerEnvironment(t *testing.T) {
	names := Names()
	for _, want := range []string{
		"ARGUS_TASK_ID", "ARGUS_ARCHETYPE", "ARGUS_MODEL", "ARGUS_PROFILE",
		"CODEX_HOME", "CODEX_SQLITE_HOME", "CLAUDE_CONFIG_DIR",
		claudeenv.ForcePersistenceVar,
	} {
		if !slices.Contains(names, want) {
			t.Errorf("denylist missing %s", want)
		}
	}
	for _, m := range claudeenv.ParentSessionMarkers {
		if !slices.Contains(names, m) {
			t.Errorf("denylist missing Claude session marker %s", m)
		}
	}
	for _, m := range claudeenv.AuthOverrides {
		if !slices.Contains(names, m) {
			t.Errorf("denylist missing auth override %s", m)
		}
	}
	for _, n := range names {
		if strings.HasPrefix(n, "ARGUS_TEST_") {
			t.Errorf("denylist must not strip test-owned %s", n)
		}
	}
}

// TestEveryTestPackageInstallsScrub walks the repo and fails when a package
// with tests has no TestMain that calls testenv.Main/Scrub, so a new package
// cannot silently reintroduce worker-env contamination.
func TestEveryTestPackageInstallsScrub(t *testing.T) {
	root := filepath.Join("..", "..")
	hasTests := map[string]bool{}
	scrubs := map[string]bool{}
	pkgNames := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".claude", "web-workspace", "web-tests", "macos", "vendor", "testdata":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Dir(path)
		hasTests[dir] = true
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return perr
		}
		if prev, seen := pkgNames[dir]; !seen || strings.HasSuffix(prev, "_test") {
			pkgNames[dir] = f.Name.Name
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "TestMain" || fn.Recv != nil {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "testenv" && (sel.Sel.Name == "Main" || sel.Sel.Name == "Scrub") {
						scrubs[dir] = true
					}
				}
				return true
			})
			// A TestMain that delegates to a same-package helper must still call Scrub there.
			if !scrubs[dir] {
				scrubs[dir] = delegatesToScrubbingHelper(filepath.Dir(path), fn)
			}
		}
		return nil
	})
	testutil.NoError(t, err)
	testutil.Equal(t, len(hasTests) > 20, true)
	for dir := range hasTests {
		// This package IS the implementation; its main_test.go calls Main unqualified.
		if filepath.Base(dir) == "testenv" {
			continue
		}
		if !scrubs[dir] {
			t.Errorf("%s: test package has no TestMain calling testenv.Main/Scrub.\n%s", filepath.ToSlash(dir), missingScrubSnippet(strings.TrimPrefix(filepath.ToSlash(dir), "../../"), pkgNames[dir]))
		}
	}
}

// delegatesToScrubbingHelper accepts TestMain bodies that call a helper func
// in the same directory which itself references testenv.Scrub/Main.
func delegatesToScrubbingHelper(dir string, tm *ast.FuncDecl) bool {
	called := map[string]bool{}
	ast.Inspect(tm, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok {
				called[id.Name] = true
			}
		}
		return true
	})
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !called[fn.Name.Name] {
				continue
			}
			found := false
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "testenv" && (sel.Sel.Name == "Main" || sel.Sel.Name == "Scrub") {
						found = true
					}
				}
				return true
			})
			if found {
				return true
			}
		}
	}
	return false
}

// missingScrubSnippet renders the paste-ready main_test.go for a package the
// guard found without the scrub. If the package already has a TestMain, call
// testenv.Scrub() at its top instead of adding a second one.
func missingScrubSnippet(dir, pkg string) string {
	return "Fix: add " + dir + "/main_test.go (or call testenv.Scrub() at the top of the existing TestMain):\n\n" +
		"package " + pkg + "\n\n" +
		"import (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/argus-foundry/argus/internal/testenv\"\n)\n\n" +
		"func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }\n\n" +
		"func TestEnvScrubbed(t *testing.T) { testenv.AssertScrubbed(t) }\n\n" +
		"See context/knowledge/testing.md \"Environment hermeticity\"."
}

func TestMissingScrubSnippet_IsPasteReady(t *testing.T) {
	got := missingScrubSnippet("internal/foo", "foo")
	for _, want := range []string{
		"internal/foo/main_test.go",
		"package foo\n",
		"os.Exit(testenv.Main(m))",
		"testenv.AssertScrubbed(t)",
		"github.com/argus-foundry/argus/internal/testenv",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("snippet missing %q:\n%s", want, got)
		}
	}
}
