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

// The tests of a callee of Rust: what is read of testdata/callee/rust/fixture, and its C export, built and called by each caller.

// loadRustFixture reads testdata/callee/rust/fixture, with the warnings that it gives. It skips the test if the tests are short, as it runs cargo, with the toolchain of rustdocToolchain.
func loadRustFixture(t *testing.T) (*calleeDescription, []string) {
	t.Helper()
	lookTool(t, "cargo")
	var warnings []string
	description, err := loadRust("./testdata/callee/rust/fixture", "", func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	})
	if err != nil {
		t.Fatal(err)
	}
	return description, warnings
}

// TestLoadRustBindsWhatItSupportsAndSkipsTheRest checks what is bound of the fixture, functions in the order of their names, then each struct with its fields in the order of their declarations and its methods in the order of their names, and that each of the rest is warned of.
func TestLoadRustBindsWhatItSupportsAndSkipsTheRest(t *testing.T) {
	description, warnings := loadRustFixture(t)
	var bound []string
	for _, boundFunc := range description.Funcs {
		bound = append(bound, boundFunc.Name)
	}
	for _, handle := range description.Handles {
		for _, boundField := range handle.Fields {
			bound = append(bound, handle.Name+"."+boundField.Name)
		}
		for _, method := range handle.Methods {
			bound = append(bound, handle.Name+"."+method.Name+"()")
		}
	}
	want := []string{"invalid", "keep", "merge", "new_counter", "panics", "rename", "reverse", "upper", "visit", "widen", "Counter.name", "Counter.total", "Counter.ratio", "Counter.raw", "Counter.flag", "Counter.add()", "Counter.copy()", "Counter.describe()", "Counter.each()"}
	if !slices.Equal(bound, want) {
		t.Errorf("bound %v\nwant  %v", bound, want)
	}
	for _, skipped := range []string{"type Kind", "func identity", "func keys", "func kind_of", "field Counter.peer", "field Counter.tags", "method Counter.into_name"} {
		if !slices.ContainsFunc(warnings, func(warning string) bool { return strings.HasPrefix(warning, "skipping "+skipped+":") }) {
			t.Errorf("no warning of %s in %q", skipped, warnings)
		}
	}
}

// buildRustFixtureCExport generates the C export of testdata/callee/rust/fixture and builds it into the static library libfixture.a in the directory out, returning the callee description of the fixture.
func buildRustFixtureCExport(t *testing.T, cargo, out string) *calleeDescription {
	t.Helper()
	description, _ := loadRustFixture(t)
	// The library is named after the directory of the C export.
	cexportDir := filepath.Join(t.TempDir(), "fixture")
	if err := writeCExport(description, cexportDir, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	args := []string{"build", "--release", "--manifest-path", filepath.Join(cexportDir, "Cargo.toml")}
	built := filepath.Join(cexportDir, "target", "release")
	if runtime.GOOS == "windows" {
		// As the caller of Rust is built, to be linked by the MinGW linker that comes with Lean, or the one that cgo runs.
		const target = "x86_64-pc-windows-gnu"
		args = append(args, "--target", target)
		built = filepath.Join(cexportDir, "target", target, "release")
	}
	runCommand(t, "", cargo, args...)
	archive, err := os.ReadFile(filepath.Join(built, "libfixture.a"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(out, "libfixture.a"), archive)
	return description
}

// TestRustCalleeWithLeanCaller links the C export of testdata/callee/rust/fixture with the caller of Lean, and runs it. A caller of Rust links a callee of Rust directly, so there is no test of one.
func TestRustCalleeWithLeanCaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("not linked on Windows yet: the standard library of Rust needs ntdll and synchronization, which the toolchain of Lean does not have")
	}
	cargo := lookTool(t, "cargo")
	lake := lookTool(t, "lake")
	out := t.TempDir()
	description := buildRustFixtureCExport(t, cargo, out)
	checkCaller(t, buildLeanCaller(t, lake, out, description))
}

// TestRustCalleeWithGoCaller links the C export of testdata/callee/rust/fixture with the caller of Go, and runs it.
func TestRustCalleeWithGoCaller(t *testing.T) {
	cargo := lookTool(t, "cargo")
	out := t.TempDir()
	description := buildRustFixtureCExport(t, cargo, out)
	checkCaller(t, buildGoCaller(t, out, description))
}
