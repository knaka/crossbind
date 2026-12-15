package crossbind

import (
	"path/filepath"
	"strings"
	"testing"
)

// The tests of a caller of Lean 4: how names become Lean names, and the caller testdata/caller/lean/Main.lean, built against the C export of each callee.

// TestLeanName checks how the names of the callee become Lean names: lowerCamelCase, with a leading acronym put in lower case as a word, words of snake_case joined, and keywords put in guillemets.
func TestLeanName(t *testing.T) {
	for name, want := range map[string]string{
		"New":         "new",
		"Walk":        "walk",
		"NewCounter":  "newCounter",
		"HTTPServer":  "httpServer",
		"ID":          "id",
		"Fun":         "«fun»",
		"arg0":        "arg0",
		"new_counter": "newCounter",
		"kind_of":     "kindOf",
		"to_http_url": "toHttpUrl",
		"_private":    "_private",
	} {
		if got := leanName(name); got != want {
			t.Errorf("leanName(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestLeanGlueLimitsMainStackOnlyForCalleeThatAsks checks that the C glue makes the stack of main smaller on Windows only when the callee has a limit, as a callee of Go has, and to half of it.
func TestLeanGlueLimitsMainStackOnlyForCalleeThatAsks(t *testing.T) {
	pkgAPI, _ := loadGoFixture(t)
	description := describe(pkgAPI)
	_, glue := generateLeanBinding(description, "Fixture")
	if !strings.Contains(string(glue), `_putenv_s("LEAN_STACK_SIZE_KB", "32768");`) {
		t.Errorf("the C glue for a callee of Go does not make the stack of main 32 MiB:\n%s", glue)
	}
	description.WindowsMaxStackSize = 0
	if _, glue := generateLeanBinding(description, "Fixture"); strings.Contains(string(glue), "LEAN_STACK_SIZE_KB") {
		t.Errorf("the C glue for a callee with no limit sets LEAN_STACK_SIZE_KB:\n%s", glue)
	}
}

// buildLeanCaller writes the binding of Lean of the callee that description describes, and its C glue, to the directory out, where the C export of the fixture is built into libfixture.a, and builds there with Lake the package testdata/caller/lean/lakefile.lean, which links them with testdata/caller/lean/Main.lean, a caller that calls each function of the fixture through the binding, returning the path of the caller.
func buildLeanCaller(t *testing.T, lake, out string, description *calleeDescription) string {
	t.Helper()
	leanSrc, glueSrc := generateLeanBinding(description, "Fixture")
	writeTestFile(t, filepath.Join(out, "Fixture.lean"), leanSrc)
	writeTestFile(t, filepath.Join(out, "Fixture.c"), glueSrc)
	for _, name := range []string{"lakefile.lean", "lean-toolchain", "Main.lean"} {
		copyTestdata(t, "caller/lean", name, out)
	}
	runCommand(t, out, lake, "build")
	return filepath.Join(out, ".lake", "build", "bin", "caller"+exeSuffix())
}
