# Plan: Lean 4 as a callee

**Not implemented.** These are notes for the work to come: nothing here has been built, and what is said of Lean's toolchain is to be checked then. Once it is implemented, what still holds moves to [design.md](design.md), in the present tense and with the reasons, and this file is removed.

[design.md](design.md) has what the plan builds on: the C ABI contract, the callee description and the generators of the bindings.

## The C export

**The unit is a module of a `lean_lib`, with the namespace it declares.** It can also be a list of modules.

The C export has two parts, the mirror image of the binding of Lean:

- **A .lean file** with an `@[export <prefix>_lean_<Function>]` definition for each function. These definitions give the functions C names, but in Lean's own ABI, which passes `lean_object *`.
- **A .c file of C glue.** It defines the C functions of the contract on top of those, converting between C values and Lean objects. For example, it runs an `IO` action with `lean_io_mk_world()`, checks the result with `lean_io_result_is_ok`, and turns `IO.Error` into the error message by calling `toString` through one more exported definition.

Lake builds the library as a static library through the facet `static` of the `lean_lib`. The caller links that, the C glue, and the static libraries of the Lean runtime from the toolchain's `lib/lean`.

## Initialization

Before the first call, `<prefix>_init` calls the following, in this order:

1. `lean_initialize_runtime_module()`
2. the module's initializer, `initialize_<module>(builtin, lean_io_mk_world())`. Its exact name follows Lean's mangling of the module name, so take it from the C that Lean generates.
3. `lean_io_mark_end_initialization()`

A thread that Lean did not start must also call `lean_initialize_thread()` before it calls in.

## Reading the module

This has to be done in Lean. Parsing the `.lean` source does not give the types of the functions, for these reasons:

- Many types are not written out. `def f := ...` leaves its type to inference. `variable` adds arguments to the definitions of a section. Implicit arguments can be bound automatically. `structure` and `deriving` generate definitions that the source does not show.
- Which constant a name refers to depends on `namespace`, `open` and `export`, and on the imported modules.
- Even the syntax can come from the imported modules, through `notation`, `macro` and `syntax`.

Settling all this is elaboration, which only Lean itself does. A `.olean` file is the result of elaborating a module, with the types and doc strings settled. So importing it is the simplest and quickest way to read the module. Elaborating the `.lean` source again with `Lean.Elab.runFrontend` would give the same information more slowly. The `.olean` format is Lean's own in-memory layout, and it changes with each version, so only the same version of Lean can read it.

The program that imports the module has to run on the same version of Lean as the callee, and has to see the `Init` and `Std` of that version. So a compiled program of Lean cannot be built into crossbind, as it would be tied to one version and would still need the toolchain. Instead, crossbind runs a script of Lean with the callee's own toolchain, as it runs `cargo` for Rust:

- crossbind keeps the script, a single `Extract.lean`, with `go:embed`.
- It writes the script to a temporary file and runs `lake env lean --run Extract.lean <module>...` in the callee's project.
  - `lake env` runs the version of Lean that the callee's `lean-toolchain` pins, with a search path that covers the callee's library.
  - `lean --run` runs `main` in the interpreter, so nothing has to be built. The functions of the package `Lean` that the script calls are native code of the toolchain, so the interpreter costs little.
- The script prints JSON to stdout, and crossbind reads it, as it reads rustdoc's JSON.

The script does as little as it can, so that it changes little between versions of Lean:

- It calls `Lean.importModules` on the modules and walks the constants of the `Environment` under the namespace.
- It skips private and auxiliary names.
- It prints each constant's name, its doc string from `Lean.findDocString?`, and its type, reduced with `instantiateMVars` and `whnf` as needed, as a plain tree of constants, applications and binders.
- It prints the fields of structures, which it recognizes with `Lean.isStructure`.

Telling which constants and types can be bound, and mapping them to kinds, is left to crossbind, in Go, as for the other callees.

**Not taken: a static mode**, which would read a restricted subset of Lean with no toolchain. The reasons are those of Rust, in [design.md](design.md#reading-the-crate-rustdoc-json), and more: a parser would have to be written by hand, and its subset would leave out most of idiomatic Lean, such as implicit arguments, `variable` and `notation`.

## What maps to what

| Lean | Kind |
| --- | --- |
| `Bool`, `UInt8`–`UInt64`, `Int8`–`Int64`, `USize`, `Float`, `Float32` | scalars |
| `String` | string; its bytes are always UTF-8 |
| `ByteArray` | bytes |
| a structure of the namespace | handle |
| `α → ... → IO Unit` with arguments of the kinds above | callback |
| `IO α` | the error, from `IO.Error` |
| `Except String α` | the error, from the string |

A function that is not in `IO` is bound as well, as one that cannot fail.

## What is particular to Lean

- *`Nat` and `Int`* are arbitrary-precision. Skip them at first. Later, bind them as 64-bit integers, with an error when a value does not fit.
- *A callback* is a C function pointer and its data, wrapped as a Lean closure.
  - The C glue needs an external class whose finalizer does nothing, as the data stays the caller's.
  - It also needs a closure built with `lean_alloc_closure` that calls the pointer.
- *Panics* of Lean are not errors. `panic!` prints and returns the default value, and cannot be caught. Document this rather than work around it.
- *Universe-polymorphic, implicit and instance arguments* are not supported, other than instance arguments that the extractor can fill in for a concrete type. Skip such functions at first.

## What it adds to what exists

- **The contract.**
  - A handle is the `lean_object *`, owning one reference. The C glue allocates results with `malloc`.
  - An optional C function `<prefix>_init` runs the initialization above. The binding calls it once, before the first call, if the description says that the callee needs it. Go and Rust do not need it.
- **The description.**
  - A field `init`, which tells that the callee needs `<prefix>_init`. A description without it reads as one with `init` false.
  - In `cexport`: the full constant names, whether a function is in `IO`, and the module initializer.
  - Names are in `lowerCamelCase`.
- **The option `--lean-callee-module`**, a module name, such as `LGmastGen.Gmast`, which may be given more than once but is still the one input. A `lean_lib` is a grouping of Lake's configuration, while `lake env` and `import` deal in module names, so the option names modules. The Lake project is the one of the current directory. `--lean-callee-project <dir>` can be added if another one has to be named.
- **The files of the C export**, a `.lean` file with a `.c` file. The path of the `.lean` file decides its module name, so the directory of `--cexport-output-dir` has to be under the `srcDir` of a `lean_lib`, and the fixed file name becomes the last part of the module name.
- **The binding of Go** names the libraries of the Lean runtime in `goSystemLibs`, or leaves them to the caller.

## Work

- [ ] The script `Extract.lean`, embedded in crossbind, and the extractor in Go that runs it with `lake env lean --run` and reads its JSON.
- [ ] The generator of the C export of Lean, with `<prefix>_init` and its call from the bindings.
- [ ] A fixture library in `testdata/callee/lean/fixture`, and tests with the callers of Rust and of Go.

## Open questions

- Which versions of Lean the script supports, and how to test them. The metaprogramming API of Lean changes between versions, so the script may need to differ by version, chosen from the callee's `lean-toolchain`.
- Whether `lake env lean --run` imports the modules of the callee as expected, and is quick enough. If it is not, crossbind can build the script as a `lean_exe` in a temporary Lake package that requires the callee, with the callee's toolchain.
- Whether the bindings should call `<prefix>_init` lazily on the first call, or have the caller call it.
