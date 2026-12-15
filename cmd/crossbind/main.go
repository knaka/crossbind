// Main package. crossbind generates the C export of a Go package and its bindings of Rust and of Lean 4; see the package github.com/knaka/crossbind for what is bound and how.
//
// Usage:
//
//	crossbind ((--go-callee-package <pattern> | --rust-callee-crate <dir>) [--cexport-symbol-prefix <prefix>] | --callee-description-input <file>)
//	    [--cexport-output-dir <dir>]
//	    [--rust-binding-output <file> [--rust-binding-link-name <name>]]
//	    [--lean-binding-output <file> [--lean-binding-c-output <file>] [--lean-binding-namespace <namespace>]]
//	    [--callee-description-output <file>]
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/knaka/crossbind"

	"github.com/spf13/pflag"
)

var appID = "crossbind"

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
	return crossbind.Generate(&crossbind.Options{
		GoCalleePackage:        params.goCalleePackage,
		RustCalleeCrate:        params.rustCalleeCrate,
		CalleeDescriptionInput: params.calleeDescriptionInput,
		CExportPrefix:          params.cexportPrefix,
		CExportDir:             params.cexportDir,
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

	pflag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s (--go-callee-package <pattern> | --rust-callee-crate <dir> | --callee-description-input <file>) [flags]\n\nFlags:\n", appID)
		pflag.PrintDefaults()
	}
	pflag.StringVar(&params.goCalleePackage, "go-callee-package", "", "the Go package of the callee, a `pattern` as go build takes it")
	pflag.StringVar(&params.cexportPrefix, "cexport-symbol-prefix", "", "the `prefix` of the C functions of the C export, the name of the package or the crate by default; not with --callee-description-input, which has the C names already")
	pflag.StringVar(&params.cexportDir, "cexport-output-dir", "", "the `directory` to write the C export to, which holds only what crossbind writes: for a callee of Go, main.go, a main package of its own; for one of Rust, Cargo.toml and src/lib.rs, a crate of its own, whose static library is named after the directory")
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
	err := crossbindEntry(&params)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", appID, err)
		os.Exit(1)
	}
}
