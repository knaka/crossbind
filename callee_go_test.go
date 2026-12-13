package crossbind

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The tests of a callee of Go: what is read of testdata/callee/go/fixture, and its C export, built and called by each caller.

// loadGoFixture loads testdata/callee/go/fixture, with the warnings that it gives.
func loadGoFixture(t *testing.T) (*api, []string) {
	t.Helper()
	var warnings []string
	pkgAPI, err := load("./testdata/callee/go/fixture", "", func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	})
	if err != nil {
		t.Fatal(err)
	}
	return pkgAPI, warnings
}

// TestLoadBindsWhatItSupportsAndSkipsTheRest checks what is bound of the fixture, functions in the order of their names, then each type with its fields in the order of their declarations and its methods in the order of their names, and that each of the rest is warned of.
func TestLoadBindsWhatItSupportsAndSkipsTheRest(t *testing.T) {
	pkgAPI, warnings := loadGoFixture(t)
	var bound []string
	for _, boundFunc := range pkgAPI.funcs {
		bound = append(bound, boundFunc.name)
	}
	for _, handle := range pkgAPI.handles {
		for _, boundField := range handle.fields {
			bound = append(bound, handle.name+"."+boundField.name)
		}
		for _, method := range handle.methods {
			bound = append(bound, handle.name+"."+method.name+"()")
		}
	}
	want := []string{"Invalid", "Merge", "NewCounter", "Panics", "Reverse", "Upper", "Counter.Name", "Counter.Total", "Counter.Ratio", "Counter.Raw", "Counter.Flag", "Counter.Add()", "Counter.Copy()", "Counter.Describe()", "Counter.Each()"}
	if !slices.Equal(bound, want) {
		t.Errorf("bound %v\nwant  %v", bound, want)
	}
	for _, skipped := range []string{"type Kind", "func Identity", "func KindOf", "func Keys", "func Sum", "field Counter.Peer", "field Counter.Tags"} {
		if !slices.ContainsFunc(warnings, func(warning string) bool { return strings.HasPrefix(warning, "skipping "+skipped+":") }) {
			t.Errorf("no warning of %s in %q", skipped, warnings)
		}
	}
}

// buildGoFixtureCExport generates the C export of testdata/callee/go/fixture and builds it into the static library libfixture.a in the directory out, returning what is bound of the fixture.
func buildGoFixtureCExport(t *testing.T, out string) *api {
	t.Helper()
	pkgAPI, _ := loadGoFixture(t)
	// Inside the module, so that the C export can import the fixture.
	cexportDir, err := os.MkdirTemp(filepath.Join("testdata", "callee", "go"), "cexport-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(cexportDir) })
	cexportSrc, err := generateCExport(pkgAPI)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(cexportDir, "main.go"), cexportSrc)
	runCommand(t, "", "go", "build", "-buildmode=c-archive", "-o", filepath.Join(out, "libfixture.a"), "./"+filepath.ToSlash(cexportDir))
	return pkgAPI
}

// skipGoCExportOnWindows skips an end-to-end test of the C export of Go on Windows, where a caller that links it fails at run time: on GitHub Actions, the caller of Rust, linked by the linker of MSVC, hangs, and the caller of Lean aborts with the fatal error "bad g0 stack" of the Go runtime, in runtime.minit. Both are yet to be looked into.
func skipGoCExportOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a caller of the C export of Go fails on Windows")
	}
}

// TestGoCalleeWithRustCaller links the C export of testdata/callee/go/fixture with the caller of Rust, and runs it.
func TestGoCalleeWithRustCaller(t *testing.T) {
	skipGoCExportOnWindows(t)
	rustc := lookTool(t, "rustc")
	out := t.TempDir()
	pkgAPI := buildGoFixtureCExport(t, out)
	checkCaller(t, buildRustCaller(t, rustc, out, pkgAPI))
}

// TestGoCalleeWithLeanCaller links the C export of testdata/callee/go/fixture with the caller of Lean, and runs it.
func TestGoCalleeWithLeanCaller(t *testing.T) {
	skipGoCExportOnWindows(t)
	lake := lookTool(t, "lake")
	out := t.TempDir()
	pkgAPI := buildGoFixtureCExport(t, out)
	checkCaller(t, buildLeanCaller(t, lake, out, pkgAPI))
}
