// Main package. crossbind generates the C export of a Go package and its bindings of Rust and of Lean 4, or that of a library crate of Rust and its bindings of Go and of Lean 4; see the package github.com/knaka/crossbind for what is bound and how.
//
// Usage:
//
//	crossbind ((--go-callee-package <pattern> | --rust-callee-crate <dir>) [--cexport-symbol-prefix <prefix>] | --callee-description-input <file>)
//	    [--cexport-output-dir <dir>]
//	    [--go-binding-output <file> [--go-binding-link-name <name>] [--go-binding-package-name <name>]]
//	    [--rust-binding-output <file> [--rust-binding-link-name <name>]]
//	    [--lean-binding-output <file> [--lean-binding-c-output <file>] [--lean-binding-namespace <namespace>]]
//	    [--callee-description-output <file>]
//	crossbind --version
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/knaka/crossbind"

	"github.com/spf13/pflag"
)

var appID = "crossbind"

// version is the version of the release, as 0.9.1, which GoReleaser sets with -ldflags "-X main.version=...". It is empty in other builds.
var version string

// versionString returns the version to show: the one that GoReleaser set, or else the one that the go command recorded, as go install does with @latest, both without the leading "v".
func versionString() string {
	if version != "" {
		return strings.TrimPrefix(version, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "(unknown)"
}

type crossbindParams struct {
	exeName string
	stdout  io.Writer
	stderr  io.Writer
	args    []string

	goCalleePackage        string
	rustCalleeCrate        string
	calleeDescriptionInput string
	cexportPrefix          string
	cexportDir             string
	goBindingFile          string
	goBindingLink          string
	goBindingPackage       string
	rustBindingFile        string
	rustBindingLink        string
	leanBindingFile        string
	leanBindingCFile       string
	leanBindingNamespace   string

	calleeDescriptionOutput string
}

// crossbindEntry is the entry point.
func crossbindEntry(params *crossbindParams) (err error) {
	if len(params.args) > 0 {
		return fmt.Errorf("unexpected arguments: %q", params.args)
	}
	inputs := 0
	for _, input := range []string{params.goCalleePackage, params.rustCalleeCrate, params.calleeDescriptionInput} {
		if input != "" {
			inputs++
		}
	}
	if inputs != 1 {
		return errors.New("exactly one of --go-callee-package, --rust-callee-crate and --callee-description-input is required")
	}
	if params.calleeDescriptionInput != "" && params.cexportPrefix != "" {
		return errors.New("--cexport-symbol-prefix cannot be given with --callee-description-input, whose description has the C names already")
	}
	if params.rustBindingFile != "" && params.rustBindingLink == "" && params.cexportDir == "" {
		return errors.New("--rust-binding-link-name is required with --rust-binding-output but without --cexport-output-dir, as it defaults to the name of that directory")
	}
	if params.goBindingFile != "" && params.goCalleePackage != "" {
		return errors.New("--go-binding-output cannot be given with --go-callee-package: import the package instead, as a program cannot hold the Go runtime of a C export next to its own")
	}
	if params.goBindingFile != "" && params.goBindingLink == "" && params.cexportDir == "" {
		return errors.New("--go-binding-link-name is required with --go-binding-output but without --cexport-output-dir, as it defaults to the name of that directory")
	}
	return crossbind.Execute(&crossbind.Options{
		GoCalleePackage:        params.goCalleePackage,
		RustCalleeCrate:        params.rustCalleeCrate,
		CalleeDescriptionInput: params.calleeDescriptionInput,
		CExportPrefix:          params.cexportPrefix,
		CExportDir:             params.cexportDir,
		GoBindingFile:          params.goBindingFile,
		GoBindingLink:          params.goBindingLink,
		GoBindingPackage:       params.goBindingPackage,
		RustBindingFile:        params.rustBindingFile,
		RustBindingLink:        params.rustBindingLink,
		LeanBindingFile:        params.leanBindingFile,
		LeanBindingCFile:       params.leanBindingCFile,
		LeanBindingNamespace:   params.leanBindingNamespace,

		CalleeDescriptionOutput: params.calleeDescriptionOutput,
		Stderr:                  params.stderr,
	})
}

func main() {
	params := crossbindParams{
		exeName: appID,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
	}
	var shouldPrintHelp bool
	pflag.BoolVarP(&shouldPrintHelp, "help", "h", false, "show help")
	var shouldPrintVersion bool
	pflag.BoolVar(&shouldPrintVersion, "version", false, "show the version")

	pflag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s (--go-callee-package <pattern> | --rust-callee-crate <dir> | --callee-description-input <file>) [flags]\n\nFlags:\n", appID)
		pflag.PrintDefaults()
	}
	pflag.StringVar(&params.goCalleePackage, "go-callee-package", "", "the Go package of the callee, a `pattern` as go build takes it")
	pflag.StringVar(&params.cexportPrefix, "cexport-symbol-prefix", "", "the `prefix` of the C functions of the C export, the name of the package or the crate by default; not with --callee-description-input, which has the C names already")
	pflag.StringVar(&params.cexportDir, "cexport-output-dir", "", "the `directory` to write the C export to, which holds only what crossbind writes: for a callee of Go, main.go, a main package of its own; for one of Rust, Cargo.toml and src/lib.rs, a crate of its own, whose static library is named after the directory")
	pflag.StringVar(&params.goBindingFile, "go-binding-output", "", "the `file` to write the binding of Go to, in a directory of its own, as it is a package; not with a callee of Go, whose package can be imported")
	pflag.StringVar(&params.goBindingLink, "go-binding-link-name", "", "the `name` of the static library, lib<name>.a, that the C export is built into and the binding of Go links, with -l<name>; the name of the directory of the C export by default, so required without --cexport-output-dir")
	pflag.StringVar(&params.goBindingPackage, "go-binding-package-name", "", "the `name` of the Go package of the binding of Go; the name of the crate by default")
	pflag.StringVar(&params.rustBindingFile, "rust-binding-output", "", "the `file` to write the binding of Rust to")
	pflag.StringVar(&params.rustBindingLink, "rust-binding-link-name", "", "the `name` of the static library, lib<name>.a, that the C export is built into and the binding of Rust links, as #[link(name = ...)] takes it; the name of the directory of the C export by default, so required without --cexport-output-dir")
	pflag.StringVar(&params.leanBindingFile, "lean-binding-output", "", "the `file` to write the binding of Lean 4 to, a .lean file; its C glue is written next to it, to the same path with the extension .c, unless --lean-binding-c-output is given")
	pflag.StringVar(&params.leanBindingCFile, "lean-binding-c-output", "", "the `file` to write the C glue of the binding of Lean 4 to; by default the path of --lean-binding-output with its extension .lean replaced by .c")
	pflag.StringVar(&params.rustCalleeCrate, "rust-callee-crate", "", "the `directory` of the Cargo package of the callee of Rust, where its Cargo.toml is, whose library crate is bound; it is read with rustdoc of a nightly toolchain, which rustup is to have")
	pflag.StringVar(&params.calleeDescriptionInput, "callee-description-input", "", "the `file` of a callee description, as --callee-description-output writes it, to read in place of a callee")
	pflag.StringVar(&params.calleeDescriptionOutput, "callee-description-output", "", "the `file` to write the callee description to, as JSON: what the bindings are generated from, for inspecting and reviewing it")
	pflag.StringVar(&params.leanBindingNamespace, "lean-binding-namespace", "", "the Lean `namespace` of the binding of Lean 4; the name of the package or the crate, capitalized, by default")

	pflag.Parse()
	params.args = pflag.Args()
	if shouldPrintHelp {
		pflag.Usage()
		return
	}
	if shouldPrintVersion {
		fmt.Printf("%s %s\n", appID, versionString())
		return
	}
	err := crossbindEntry(&params)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", appID, err)
		os.Exit(1)
	}
}
