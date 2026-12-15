package crossbind

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of a caller of Go: how names become Go names, and the caller testdata/caller/go/main.go, built against the C export of each callee but that of Go.

// TestGoName checks how the names of the callee become exported Go names: the words of snake_case joined in PascalCase, and an X before a name that has no upper case.
func TestGoName(t *testing.T) {
	for name, want := range map[string]string{
		"new":         "New",
		"new_counter": "NewCounter",
		"Counter":     "Counter",
		"HTTPServer":  "HTTPServer",
		"to_http_url": "ToHttpUrl",
		"_private":    "Private",
		"_2d":         "X2d",
		"数":           "X数",
	} {
		if got := goName(name); got != want {
			t.Errorf("goName(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestGoBindingTellsNamesApart checks the names that would clash in Go: a function with a type, a method with Close and with a getter, and a parameter with a keyword, a name that the binding uses, and another parameter.
func TestGoBindingTellsNamesApart(t *testing.T) {
	scalar := describedType{Kind: describedScalar, Scalar: "i64"}
	counter := describedType{Kind: describedHandleOf, Handle: "Counter"}
	description := &calleeDescription{
		Version: calleeDescriptionVersion,
		Callee:  calleeOrigin{Language: "rust", Package: "p", Name: "p"},
		Prefix:  "p",
		Handles: []describedHandle{{
			Name: "Counter", CName: "p_Counter",
			Fields:  []describedField{{Name: "total", CName: "p_Counter_total", Type: scalar}},
			Methods: []describedFunction{{Name: "close", CName: "p_Counter_close"}, {Name: "total", CName: "p_Counter_total_method"}},
		}},
		Funcs: []describedFunction{{
			Name: "counter", CName: "p_counter", Results: []describedType{counter},
			Params: []describedParam{{Name: "type", Type: scalar}, {Name: "string", Type: scalar}, {Name: "out0", Type: scalar}, {Name: "new_counter", Type: scalar}, {Name: "a_b", Type: scalar}, {Name: "aB", Type: scalar}},
		}},
	}
	src, err := generateGoBinding(description, "p", "p")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func Counter_(type_ int64, string_ int64, out0_ int64, newCounter_ int64, aB int64, aB_ int64) *Counter {",
		"func (recv *Counter) Close() {",
		"func (recv *Counter) Close_() {",
		"func (recv *Counter) Total() {",
		"func (recv *Counter) Total_() int64 {",
	} {
		if !strings.Contains(string(src), "\n"+want+"\n") {
			t.Errorf("no %q in\n%s", want, src)
		}
	}
}

// TestGenerateRefusesGoBindingOfGo checks that the binding of Go is refused for a callee of Go, given as a package or as a callee description, and that nothing is written then.
func TestGenerateRefusesGoBindingOfGo(t *testing.T) {
	descriptionFile := filepath.Join(t.TempDir(), "fixture.json")
	if err := Generate(&Options{GoCalleePackage: "./testdata/callee/go/fixture", CalleeDescriptionOutput: descriptionFile, Stderr: io.Discard}); err != nil {
		t.Fatal(err)
	}
	for name, opts := range map[string]Options{
		"package":     {GoCalleePackage: "./testdata/callee/go/fixture"},
		"description": {CalleeDescriptionInput: descriptionFile},
	} {
		out := filepath.Join(t.TempDir(), "out")
		opts.CExportDir = filepath.Join(out, "cexport")
		opts.GoBindingFile = filepath.Join(out, "fixture.go")
		opts.Stderr = io.Discard
		if err := Generate(&opts); err == nil || !strings.Contains(err.Error(), "import its package instead") {
			t.Errorf("%s: error %v, want one that tells to import the package", name, err)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: something is written: %v", name, err)
		}
	}
}

// buildGoCaller writes the binding of Go of the callee that description describes to the directory out, where the C export of the fixture is built into libfixture.a, and builds there the module testdata/caller/go, a caller that calls each function of the fixture through the binding, returning the path of the caller. It vets them first, as the pointers of the binding are what vet looks at.
func buildGoCaller(t *testing.T, out string, description *calleeDescription) string {
	t.Helper()
	bindingSrc, err := generateGoBinding(description, "fixture", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	bindingDir := filepath.Join(out, "fixture")
	if err := os.Mkdir(bindingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(bindingDir, "fixture_gen.go"), bindingSrc)
	copyTestdata(t, "caller/go/fixture", "link.go", bindingDir)
	copyTestdata(t, "caller/go", "go.mod", out)
	copyTestdata(t, "caller/go", "main.go", out)
	runCommand(t, out, "go", "vet", "./...")
	callerBin := filepath.Join(out, "main"+exeSuffix())
	runCommand(t, out, "go", "build", "-o", callerBin, ".")
	return callerBin
}
