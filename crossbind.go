// Package crossbind lets a caller of one language link in a callee of another as a static library and call its functions as its own, by generating two pieces of code: the C export, in the language of the callee, which exports the functions that the callee exports in its own language again as C functions, and the binding, in the language of the caller, which calls them. The calls go through the C ABI, which the C export and the binding hide, as go/crosscall hides the JSON-RPC messages of the calls it makes.
//
// The callee is a Go package, whose C export is a main package of Go to be built with `go build -buildmode=c-archive`, or a library crate of Rust, whose C export is a crate to be built with `cargo build --release`; what follows is of a Go package, and callee_rust.go has what is bound of a crate. The caller is of Rust, of Go, whose binding calls the C export through cgo, or of Lean 4, whose binding is a .lean file of declarations with a .c file of C glue, as Lean calls C only through functions that take its own objects. A callee of Go has no binding of Go, as its package can be imported.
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
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// Options tells Execute what to bind and where to write it. Exactly one of GoCalleePackage, RustCalleeCrate and CalleeDescriptionInput is required, and RustBindingLink if RustBindingFile is given without CExportDir, as is GoBindingLink if GoBindingFile is; the rest have defaults. Without any of CExportDir, GoBindingFile, RustBindingFile, LeanBindingFile and CalleeDescriptionOutput, Execute only reads the callee, to check that it can be.
type Options struct {
	// GoCalleePackage is the Go package of the callee, a pattern as go build takes it.
	GoCalleePackage string
	// RustCalleeCrate is the directory of the Cargo package of the callee, where its Cargo.toml is, whose library crate is bound. It is read with the rustdoc of rustdocToolchain, which cargo of rustup is to have.
	RustCalleeCrate string
	// CalleeDescriptionInput is a file of a callee description, as CalleeDescriptionOutput writes it, to read in place of a callee.
	CalleeDescriptionInput string
	// CExportPrefix is the prefix of the C functions of the C export, the name of the package or the crate by default. Not with CalleeDescriptionInput, which has the C names already.
	CExportPrefix string
	// CExportDir is the directory to write the C export to, which holds only what crossbind writes: for a callee of Go, main.go, a main package of its own; for one of Rust, Cargo.toml and src/lib.rs, a crate of its own, whose static library is named after the directory. None if empty.
	CExportDir string
	// GoBindingFile is the file to write the binding of Go to, none if empty. Not for a callee of Go, which a caller of Go imports directly.
	GoBindingFile string
	// GoBindingLink is the name of the static library, lib<name>.a, that the C export is built into and the binding of Go links, with -l<name>; the name of the directory of the C export by default, so required without CExportDir.
	GoBindingLink string
	// GoBindingPackage is the name of the Go package of the binding of Go; the name of the crate by default.
	GoBindingPackage string
	// RustBindingFile is the file to write the binding of Rust to, none if empty.
	RustBindingFile string
	// RustBindingLink is the name of the static library, lib<name>.a, that the C export is built into and the binding of Rust links, as #[link(name = ...)] takes it; the name of the directory of the C export by default, so required without CExportDir.
	RustBindingLink string
	// LeanBindingFile is the file to write the binding of Lean 4 to, a .lean file, none if empty.
	LeanBindingFile string
	// LeanBindingCFile is the file to write the C glue of the binding of Lean 4 to; by default the path of LeanBindingFile with its extension replaced by .c.
	LeanBindingCFile string
	// LeanBindingNamespace is the Lean namespace of the binding of Lean 4; the name of the package or the crate, capitalized, by default.
	LeanBindingNamespace string
	// CalleeDescriptionOutput is the file to write the callee description to, as JSON, none if empty.
	CalleeDescriptionOutput string
	// Stderr receives the warnings of what is skipped and the errors of rustfmt; os.Stderr if nil.
	Stderr io.Writer
}

// Execute reads the callee, the package of opts.GoCalleePackage or the crate of opts.RustCalleeCrate, warning of what it skips, or the callee description of opts.CalleeDescriptionInput, and writes what opts asks for of it: its C export, its bindings and its callee description, or nothing.
func Execute(opts *Options) error {
	inputs := 0
	for _, input := range []string{opts.GoCalleePackage, opts.RustCalleeCrate, opts.CalleeDescriptionInput} {
		if input != "" {
			inputs++
		}
	}
	if inputs != 1 {
		return errors.New("exactly one of the callee package, the callee crate and the file of a callee description is required")
	}
	if opts.CalleeDescriptionInput != "" && opts.CExportPrefix != "" {
		return errors.New("the prefix of the C functions cannot be given with a callee description, which has the C names already")
	}
	if opts.RustBindingFile != "" && opts.RustBindingLink == "" && opts.CExportDir == "" {
		return errors.New("the name of the library that the binding of Rust links is required without the directory of the C export, whose name it defaults to")
	}
	if opts.GoBindingFile != "" && opts.GoCalleePackage != "" {
		return errGoBindingOfGo
	}
	if opts.GoBindingFile != "" && opts.GoBindingLink == "" && opts.CExportDir == "" {
		return errors.New("the name of the library that the binding of Go links is required without the directory of the C export, whose name it defaults to")
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	warn := func(format string, args ...any) {
		fmt.Fprintf(stderr, "crossbind: "+format+"\n", args...)
	}
	var description *calleeDescription
	var err error
	switch {
	case opts.CalleeDescriptionInput != "":
		description, err = readCalleeDescription(opts.CalleeDescriptionInput)
	case opts.RustCalleeCrate != "":
		description, err = loadRust(opts.RustCalleeCrate, opts.CExportPrefix, warn)
	case opts.GoCalleePackage != "":
		description, err = loadGo(opts.GoCalleePackage, opts.CExportPrefix, warn)
	default:
		// Not reached, as the check above lets through exactly one of them.
		err = errors.New("no callee is given")
	}
	if err != nil {
		return err
	}
	// The binding of Go is only generated here, and written below: it may be refused, as for a callee of Go or a name that cannot be a package's, and then no file is to be written.
	var goBindingSrc []byte
	if opts.GoBindingFile != "" {
		if description.Callee.Language == "go" {
			return errGoBindingOfGo
		}
		goBindingPackage := opts.GoBindingPackage
		if goBindingPackage == "" {
			goBindingPackage = description.Callee.Name
		}
		if !token.IsIdentifier(goBindingPackage) || goBindingPackage == "_" {
			return fmt.Errorf("%q cannot name the Go package of the binding of Go", goBindingPackage)
		}
		goBindingLink, err := linkName(opts.GoBindingLink, opts.CExportDir)
		if err != nil {
			return err
		}
		if goBindingSrc, err = generateGoBinding(description, goBindingPackage, goBindingLink); err != nil {
			return err
		}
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
	// As openrpcgen does: the Rust code is laid out close to rustfmt's, and finished by it where it is at hand.
	formatRust := func(path string) error {
		// Run rather than only looked up: rustup puts a rustfmt on PATH that fails where the toolchain does not have the component.
		if err := exec.Command("rustfmt", "--version").Run(); err != nil {
			return nil
		}
		rustfmt := exec.Command("rustfmt", "--edition", "2021", path)
		rustfmt.Stderr = stderr
		if err := rustfmt.Run(); err != nil {
			return fmt.Errorf("formatting %s with rustfmt: %w", path, err)
		}
		return nil
	}
	if opts.CExportDir != "" {
		if err := writeCExport(description, opts.CExportDir, formatRust); err != nil {
			return err
		}
	}
	if opts.GoBindingFile != "" {
		if err := writeFile(opts.GoBindingFile, goBindingSrc); err != nil {
			return err
		}
	}
	if opts.RustBindingFile != "" {
		rustBindingLink, err := linkName(opts.RustBindingLink, opts.CExportDir)
		if err != nil {
			return err
		}
		if err := writeFile(opts.RustBindingFile, generateRustBinding(description, rustBindingLink)); err != nil {
			return err
		}
		if err := formatRust(opts.RustBindingFile); err != nil {
			return err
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

// errGoBindingOfGo refuses the binding of Go for a callee of Go.
var errGoBindingOfGo = errors.New("a callee of Go has no binding of Go: import its package instead, as a program cannot hold the Go runtime of a C export next to its own")

// linkName is the name of the static library that a binding links: link, or the name of the directory of the C export, cexportDir, if it is empty.
func linkName(link, cexportDir string) (string, error) {
	if link != "" {
		return link, nil
	}
	cexportAbsDir, err := filepath.Abs(cexportDir)
	if err != nil {
		return "", err
	}
	return filepath.Base(cexportAbsDir), nil
}

// writeCExport writes the files of the C export of the callee that description describes to the directory cexportDir: for a callee of Go, main.go, and for one of Rust, Cargo.toml and src/lib.rs, which rustfmt lays out if it is at hand.
func writeCExport(description *calleeDescription, cexportDir string, rustfmt func(path string) error) error {
	files := map[string][]byte{}
	switch description.Callee.Language {
	case "go":
		cexportSrc, err := generateGoCExport(description)
		if err != nil {
			return err
		}
		files["main.go"] = cexportSrc
	case "rust":
		// generateRustCExport needs the directory to be there.
		if err := os.MkdirAll(cexportDir, 0o755); err != nil {
			return err
		}
		var err error
		if files, err = generateRustCExport(description, cexportDir); err != nil {
			return err
		}
	default:
		return fmt.Errorf("no C export can be generated for a callee of %q", description.Callee.Language)
	}
	for name, data := range files {
		path := filepath.Join(cexportDir, filepath.FromSlash(name))
		if err := writeFile(path, data); err != nil {
			return err
		}
		if strings.HasSuffix(name, ".rs") {
			if err := rustfmt(path); err != nil {
				return err
			}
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
