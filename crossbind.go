// Package crossbind lets a caller of one language link in a callee of another as a static library and call its functions as its own, by generating two pieces of code: the C export, in the language of the callee, which exports the functions that the callee exports in its own language again as C functions, and the binding, in the language of the caller, which calls them. The calls go through the C ABI, which the C export and the binding hide, as go/crosscall hides the JSON-RPC messages of the calls it makes.
//
// The callee is a Go package for now, whose C export is a main package of Go to be built with `go build -buildmode=c-archive`. The caller is of Rust or of Lean 4, whose binding is a .lean file of declarations with a .c file of C glue, as Lean calls C only through functions that take its own objects.
//
// The package is read from its source and type-checked, without being built or run: the C export has to exist when the archive is built, and reflection cannot list the functions of a package anyway.
//
// The exported functions of the package, the exported methods of its exported struct types, and the exported fields of those types, read only, are bound if all their types are supported, and the others are skipped with a warning:
//
//   - bool, the integer types and the floating-point types, the integers as wide as they are on a 64-bit platform.
//   - string and []byte, copied each way, except to a callback, which borrows them for the call.
//   - An exported struct type of the package, T or *T, which the caller holds as a handle (runtime/cgo.Handle) that it releases. A handle of T holds a copy of the value.
//   - A function with no results and parameters of the types above other than handles, as a callback, which the caller gives as a C function with a pointer to its data.
//   - An error as the last result, which becomes the message of the error that the binding returns. A panic of such a function is returned as an error too.
//
// Each C function takes its results through pointers after its arguments, and returns the error message, to be released with <prefix>_free, or NULL, if the Go function returns an error. Named types other than the struct types, maps, other slices, interfaces, channels, generics, and variadic functions are not supported yet.
package crossbind

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// Options tells Generate what to bind and where to write it. Exactly one of GoCalleePackage and CalleeDescriptionInput is required, and RustBindingLink if RustBindingFile is given without CExportDir; the rest have defaults. Without any of CExportDir, RustBindingFile, LeanBindingFile and CalleeDescriptionOutput, Generate only reads the callee, to check that it can be.
type Options struct {
	// GoCalleePackage is the Go package of the callee, a pattern as go build takes it.
	GoCalleePackage string
	// CalleeDescriptionInput is a file of a callee description, as CalleeDescriptionOutput writes it, to read in place of a callee.
	CalleeDescriptionInput string
	// CExportPrefix is the prefix of the C functions of the C export, the package name by default. Not with CalleeDescriptionInput, which has the C names already.
	CExportPrefix string
	// CExportDir is the directory to write the C export to, which holds only what crossbind writes: for a callee of Go, main.go, a main package of its own. None if empty.
	CExportDir string
	// RustBindingFile is the file to write the binding of Rust to, none if empty.
	RustBindingFile string
	// RustBindingLink is the name of the static library, lib<name>.a, that the C export is built into and the binding of Rust links, as #[link(name = ...)] takes it; the name of the directory of the C export by default, so required without CExportDir.
	RustBindingLink string
	// LeanBindingFile is the file to write the binding of Lean 4 to, a .lean file, none if empty.
	LeanBindingFile string
	// LeanBindingCFile is the file to write the C glue of the binding of Lean 4 to; by default the path of LeanBindingFile with its extension replaced by .c.
	LeanBindingCFile string
	// LeanBindingNamespace is the Lean namespace of the binding of Lean 4; the package name, capitalized, by default.
	LeanBindingNamespace string
	// CalleeDescriptionOutput is the file to write the callee description to, as JSON, none if empty.
	CalleeDescriptionOutput string
	// Stderr receives the warnings of what is skipped and the errors of rustfmt; os.Stderr if nil.
	Stderr io.Writer
}

// Generate reads the callee, the package of opts.GoCalleePackage, warning of what it skips, or the callee description of opts.CalleeDescriptionInput, and writes what opts asks for of it: its C export, its bindings and its callee description, or nothing.
func Generate(opts *Options) error {
	if (opts.GoCalleePackage == "") == (opts.CalleeDescriptionInput == "") {
		return errors.New("exactly one of the callee package and the file of a callee description is required")
	}
	if opts.CalleeDescriptionInput != "" && opts.CExportPrefix != "" {
		return errors.New("the prefix of the C functions cannot be given with a callee description, which has the C names already")
	}
	if opts.RustBindingFile != "" && opts.RustBindingLink == "" && opts.CExportDir == "" {
		return errors.New("the name of the library that the binding of Rust links is required without the directory of the C export, whose name it defaults to")
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	var description *calleeDescription
	if opts.CalleeDescriptionInput != "" {
		var err error
		if description, err = readCalleeDescription(opts.CalleeDescriptionInput); err != nil {
			return err
		}
	} else {
		pkgAPI, err := load(opts.GoCalleePackage, opts.CExportPrefix, func(format string, args ...any) {
			fmt.Fprintf(stderr, "crossbind: "+format+"\n", args...)
		})
		if err != nil {
			return err
		}
		description = describe(pkgAPI)
	}
	if opts.CalleeDescriptionOutput != "" {
		descriptionJSON, err := marshalCalleeDescription(description)
		if err != nil {
			return err
		}
		if err := writeFile(opts.CalleeDescriptionOutput, descriptionJSON); err != nil {
			return err
		}
	}
	if opts.CExportDir != "" {
		if description.Callee.Language != "go" {
			return fmt.Errorf("no C export can be generated for a callee of %q", description.Callee.Language)
		}
		cexportSrc, err := generateCExport(description)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(opts.CExportDir, "main.go"), cexportSrc); err != nil {
			return err
		}
	}
	if opts.RustBindingFile != "" {
		rustBindingLink := opts.RustBindingLink
		if rustBindingLink == "" {
			cexportAbsDir, err := filepath.Abs(opts.CExportDir)
			if err != nil {
				return err
			}
			rustBindingLink = filepath.Base(cexportAbsDir)
		}
		if err := writeFile(opts.RustBindingFile, generateRustBinding(description, rustBindingLink)); err != nil {
			return err
		}
		// As openrpcgen does: the Rust code is laid out close to rustfmt's, and finished by it where it is at hand.
		if _, err := exec.LookPath("rustfmt"); err == nil {
			rustfmt := exec.Command("rustfmt", "--edition", "2021", opts.RustBindingFile)
			rustfmt.Stderr = stderr
			if err := rustfmt.Run(); err != nil {
				return fmt.Errorf("formatting %s with rustfmt: %w", opts.RustBindingFile, err)
			}
		}
	}
	if opts.LeanBindingFile != "" {
		leanBindingCFile := opts.LeanBindingCFile
		if leanBindingCFile == "" {
			leanBindingCFile = strings.TrimSuffix(opts.LeanBindingFile, filepath.Ext(opts.LeanBindingFile)) + ".c"
		}
		leanBindingNamespace := opts.LeanBindingNamespace
		if leanBindingNamespace == "" {
			leanBindingNamespace = capitalize(description.Callee.Name)
		}
		leanSrc, glueSrc := generateLeanBinding(description, leanBindingNamespace)
		if err := writeFile(opts.LeanBindingFile, leanSrc); err != nil {
			return err
		}
		if err := writeFile(leanBindingCFile, glueSrc); err != nil {
			return err
		}
	}
	return nil
}

// capitalize puts the first letter of name in upper case, as gmast becomes Gmast.
func capitalize(name string) string {
	runes := []rune(name)
	if len(runes) > 0 {
		runes[0] = unicode.ToUpper(runes[0])
	}
	return string(runes)
}

// writeFile writes data to the file at path, making the directories it is in if they are not there.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
