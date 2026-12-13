package crossbind

import (
	"path/filepath"
	"testing"
)

// The tests of a caller of Lean 4: how names become Lean names, and the caller testdata/caller/lean/Main.lean, built against the C export of each callee.

// TestLeanName checks how Go names become Lean names: lowerCamelCase, with a leading acronym put in lower case as a word, and keywords put in guillemets.
func TestLeanName(t *testing.T) {
	for name, want := range map[string]string{
		"New":        "new",
		"Walk":       "walk",
		"NewCounter": "newCounter",
		"HTTPServer": "httpServer",
		"ID":         "id",
		"Fun":        "«fun»",
		"arg0":       "arg0",
	} {
		if got := leanName(name); got != want {
			t.Errorf("leanName(%q) = %q, want %q", name, got, want)
		}
	}
}

// buildLeanCaller writes the binding of Lean of pkgAPI and its C glue to the directory out, where the C export of the fixture is built into libfixture.a, and builds there with Lake the package testdata/caller/lean/lakefile.lean, which links them with testdata/caller/lean/Main.lean, a caller that calls each function of the fixture through the binding, returning the path of the caller.
func buildLeanCaller(t *testing.T, lake, out string, pkgAPI *api) string {
	t.Helper()
	leanSrc, glueSrc := generateLeanBinding(pkgAPI, "Fixture")
	writeTestFile(t, filepath.Join(out, "Fixture.lean"), leanSrc)
	writeTestFile(t, filepath.Join(out, "Fixture.c"), glueSrc)
	for _, name := range []string{"lakefile.lean", "lean-toolchain", "Main.lean"} {
		copyTestdata(t, "caller/lean", name, out)
	}
	runCommand(t, out, lake, "build")
	return filepath.Join(out, ".lake", "build", "bin", "caller"+exeSuffix())
}
