package crossbind

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// The tests of the callee description, whatever the language of the callee.

// TestCalleeDescriptionSurvivesJSON checks that the callee description of testdata/callee/go/fixture comes back the same from its JSON, and that the C export and the bindings generated from what comes back are the same.
func TestCalleeDescriptionSurvivesJSON(t *testing.T) {
	pkgAPI, _ := loadGoFixture(t)
	description := describe(pkgAPI)
	descriptionJSON, err := marshalCalleeDescription(description)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := unmarshalCalleeDescription(descriptionJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, description) {
		t.Errorf("decoded %+v\nwant    %+v", *decoded, *description)
	}
	decodedCExport, err := generateGoCExport(decoded)
	if err != nil {
		t.Fatal(err)
	}
	cexport, err := generateGoCExport(description)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decodedCExport, cexport) {
		t.Error("the C export differs")
	}
	if !bytes.Equal(generateRustBinding(decoded, "fixture"), generateRustBinding(description, "fixture")) {
		t.Error("the binding of Rust differs")
	}
	decodedLean, decodedGlue := generateLeanBinding(decoded, "Fixture")
	lean, glue := generateLeanBinding(description, "Fixture")
	if !bytes.Equal(decodedLean, lean) || !bytes.Equal(decodedGlue, glue) {
		t.Error("the binding of Lean differs")
	}
}

// TestGenerateFromCalleeDescriptionFile checks that Generate writes the same files from the callee description that it writes of the fixture of each callee language as from the fixture itself.
func TestGenerateFromCalleeDescriptionFile(t *testing.T) {
	for language, test := range map[string]struct {
		setCallee func(opts *Options)
		cexport   []string
	}{
		"go":   {func(opts *Options) { opts.GoCalleePackage = "./testdata/callee/go/fixture" }, []string{"main.go"}},
		"rust": {func(opts *Options) { opts.RustCalleeCrate = "./testdata/callee/rust/fixture" }, []string{"Cargo.toml", "src/lib.rs"}},
	} {
		t.Run(language, func(t *testing.T) {
			if language == "rust" {
				lookTool(t, "cargo")
			}
			dir := t.TempDir()
			// outputs are the options of the outputs, all of them, to the directory out.
			outputs := func(out string) Options {
				return Options{
					CExportDir:      filepath.Join(dir, out, "cexport"),
					RustBindingFile: filepath.Join(dir, out, "fixture.rs"),
					LeanBindingFile: filepath.Join(dir, out, "Fixture.lean"),
					Stderr:          io.Discard,
				}
			}
			names := []string{"fixture.rs", "Fixture.lean", "Fixture.c"}
			if language != "go" {
				names = append(names, "fixture.go")
			}
			descriptionFile := filepath.Join(dir, "fixture.json")
			fromCallee := outputs("callee")
			test.setCallee(&fromCallee)
			fromCallee.CalleeDescriptionOutput = descriptionFile
			if language != "go" {
				fromCallee.GoBindingFile = filepath.Join(dir, "callee", "fixture.go")
			}
			if err := Generate(&fromCallee); err != nil {
				t.Fatal(err)
			}
			fromDescription := outputs("description")
			fromDescription.CalleeDescriptionInput = descriptionFile
			if language != "go" {
				fromDescription.GoBindingFile = filepath.Join(dir, "description", "fixture.go")
			}
			if err := Generate(&fromDescription); err != nil {
				t.Fatal(err)
			}
			for _, name := range test.cexport {
				names = append(names, "cexport/"+name)
			}
			for _, name := range names {
				want, err := os.ReadFile(filepath.Join(dir, "callee", name))
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(filepath.Join(dir, "description", name))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s from the description differs from the one from the callee", name)
				}
			}
		})
	}
}

// TestGenerateRefusesPrefixWithCalleeDescription checks that the prefix of the C functions is refused with a callee description, which has the C names already, rather than ignored.
func TestGenerateRefusesPrefixWithCalleeDescription(t *testing.T) {
	err := Generate(&Options{CalleeDescriptionInput: "fixture.json", CExportPrefix: "other"})
	if err == nil || !strings.Contains(err.Error(), "prefix") {
		t.Errorf("error %v, want one of the prefix", err)
	}
}

// TestUnmarshalCalleeDescriptionRefusesWhatCannotBeGenerated checks that a callee description is refused if it is of another version, has a field that is not known, or has a type that the generators could not write code of.
func TestUnmarshalCalleeDescriptionRefusesWhatCannotBeGenerated(t *testing.T) {
	// valid is a description with a handle type and a function, in which each case replaces the text of the function.
	const valid = `{"version": 1, "callee": {"language": "go", "package": "example.com/p", "name": "p"}, "prefix": "p",
		"handles": [{"name": "T", "cName": "p_T", "fields": [], "methods": []}],
		"funcs": [FUNC]}`
	if _, err := unmarshalCalleeDescription([]byte(strings.Replace(valid, "FUNC", `{"name": "F", "cName": "p_F", "params": [], "results": [{"kind": "handle", "handle": "T"}], "returnsError": false}`, 1))); err != nil {
		t.Fatalf("the valid description is refused: %v", err)
	}
	for name, test := range map[string]struct{ description, wantError string }{
		"another version": {
			strings.Replace(strings.Replace(valid, `"version": 1`, `"version": 2`, 1), "FUNC", "", 1),
			"version 2",
		},
		"an unknown field": {
			strings.Replace(valid, "FUNC", `{"name": "F", "cName": "p_F", "params": [], "results": [], "returnsError": false, "init": true}`, 1),
			`unknown field "init"`,
		},
		"an unknown scalar": {
			strings.Replace(valid, "FUNC", `{"name": "F", "cName": "p_F", "params": [], "results": [{"kind": "scalar", "scalar": "i128"}], "returnsError": false}`, 1),
			`unknown scalar "i128"`,
		},
		"an unknown handle type": {
			strings.Replace(valid, "FUNC", `{"name": "F", "cName": "p_F", "params": [], "results": [{"kind": "handle", "handle": "U"}], "returnsError": false}`, 1),
			`unknown handle type "U"`,
		},
		"a callback as a result": {
			strings.Replace(valid, "FUNC", `{"name": "F", "cName": "p_F", "params": [], "results": [{"kind": "callback"}], "returnsError": false}`, 1),
			"a callback is only a parameter",
		},
		"a function without a C name": {
			strings.Replace(valid, "FUNC", `{"name": "F", "params": [], "results": [], "returnsError": false}`, 1),
			"no C name",
		},
	} {
		_, err := unmarshalCalleeDescription([]byte(test.description))
		if err == nil || !strings.Contains(err.Error(), test.wantError) {
			t.Errorf("%s: error %v, want one with %q", name, err, test.wantError)
		}
	}
}

// TestGenerateWithoutWorkingRustfmt checks that Generate leaves the binding of Rust as it is where the rustfmt on PATH does not run, as the one of rustup does not where the toolchain does not have the component.
func TestGenerateWithoutWorkingRustfmt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the rustfmt that fails is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rustfmt"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	binding := filepath.Join(dir, "fixture.rs")
	if err := Generate(&Options{GoCalleePackage: "./testdata/callee/go/fixture", RustBindingFile: binding, RustBindingLink: "fixture", Stderr: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(binding); err != nil {
		t.Error(err)
	}
}
