package crossbind

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tests of a callee of Go: what is read of testdata/callee/go/fixture, and its C export, built and called by each caller.

// loadGoFixture loads testdata/callee/go/fixture, with the warnings that it gives.
func loadGoFixture(t *testing.T) (*calleeDescription, []string) {
	t.Helper()
	var warnings []string
	description, err := loadGo("./testdata/callee/go/fixture", "", func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	})
	if err != nil {
		t.Fatal(err)
	}
	return description, warnings
}

// TestLoadGoBindsWhatItSupportsAndSkipsTheRest checks what is bound of the fixture, functions in the order of their names, then each type with its fields in the order of their declarations and its methods in the order of their names, and that each of the rest is warned of.
func TestLoadGoBindsWhatItSupportsAndSkipsTheRest(t *testing.T) {
	description, warnings := loadGoFixture(t)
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

// buildGoFixtureCExport generates the C export of testdata/callee/go/fixture and builds it into the static library libfixture.a in the directory out, returning the callee description of the fixture.
func buildGoFixtureCExport(t *testing.T, out string) *calleeDescription {
	t.Helper()
	description, _ := loadGoFixture(t)
	// Inside the module, so that the C export can import the fixture.
	cexportDir, err := os.MkdirTemp(filepath.Join("testdata", "callee", "go"), "cexport-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(cexportDir) })
	cexportSrc, err := generateGoCExport(description)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(cexportDir, "main.go"), cexportSrc)
	runCommand(t, "", "go", "build", "-buildmode=c-archive", "-o", filepath.Join(out, "libfixture.a"), "./"+filepath.ToSlash(cexportDir))
	return description
}

// TestGoCalleeWithRustCaller links the C export of testdata/callee/go/fixture with the caller of Rust, and runs it.
func TestGoCalleeWithRustCaller(t *testing.T) {
	rustc := lookTool(t, "rustc")
	out := t.TempDir()
	description := buildGoFixtureCExport(t, out)
	checkCaller(t, buildRustCaller(t, rustc, out, description))
}

// TestGoCalleeWithLeanCaller links the C export of testdata/callee/go/fixture with the caller of Lean, and runs it.
func TestGoCalleeWithLeanCaller(t *testing.T) {
	lake := lookTool(t, "lake")
	out := t.TempDir()
	description := buildGoFixtureCExport(t, out)
	checkCaller(t, buildLeanCaller(t, lake, out, description))
}
