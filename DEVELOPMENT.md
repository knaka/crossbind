# Development notes

## Supporting Rust and Lean 4 as callees

crossbind binds a callee of Go to callers of Rust and Lean 4, and one of Rust to callers of Lean 4. This note sets out how callees of Rust and of Lean 4 are added, reusing the binding generators that exist. The order of work, below, tells what is implemented.

### What crossbind does now

The work goes in these steps, all in one Go program:

1. `load` (callee_go.go) reads the callee package with `golang.org/x/tools/go/packages` and turns what can be bound into the model `api` (api.go): its functions, its handle types with their fields and methods, and the `valueType` of each parameter and result.
2. `describe` (description.go) turns the model into the callee description, below. For a crate of Rust, `loadRust` (callee_rust.go) makes the description directly, and `readCalleeDescription` reads one from a file instead.
3. `generateGoCExport` (callee_go_cexport.go) writes the C export of a callee of Go, a main package, from the description, and `generateRustCExport` (callee_rust_cexport.go) that of one of Rust, a crate.
4. `generateRustBinding` (caller_rust.go) and `generateLeanBinding` (caller_lean.go) write the bindings from the description.

`Generate` (crossbind.go) runs the steps, and the command `cmd/crossbind` parses the options and calls it.

The files are named by role, so that the languages to come each add files of their own:

- `callee_<language>*.go`: the extractor and the generator of the C export of a callee.
- `caller_<language>.go`: the generator of the binding of a caller.
- The tests follow the same names. `callee_<language>_test.go` tests the extractor, and builds the C export of the fixture `testdata/callee/<language>/fixture` and runs each caller against it. `caller_<language>_test.go` tests what is of the caller only, and has the helper that builds the caller `testdata/caller/<language>` against a C export. `helpers_test.go` has the rest.

The bindings do not depend on Go itself. They depend only on the C functions of the C export, and on the shape of each value as it crosses the C ABI, which is what the callee description holds. The model `api` carries Go, as `*types.TypeName` and `types.BasicKind`, but only the extractor of Go and `describe` read it.

### The plan in short

- Treat the C functions of the C export as a contract that every callee language follows: the C ABI contract below.
- Split crossbind into extractors and generators. The extractor reads the callee and writes an intermediate description of its API (the callee description). The generators write the C export and the bindings from that description.
- Write all the extractors in Go, in the same program as the generators. Go reads packages of Go directly. For a crate of Rust and a module of Lean, it runs the toolchain of the user's environment, which only can read them, and reads the JSON that the toolchain writes: rustdoc's for Rust, and that of a small Lean script, kept inside crossbind, for Lean.
- Keep all the generators, those of the C exports as well as those of the bindings, in Go, in one program. That way the templates and their helpers stay in one place.
- Pass the callee description from the extractors to the generators in memory.

### The C ABI contract

Every C export provides the C functions that the bindings call, in the same shapes as the C export of Go does now:

- A function is `<prefix>_<Function>`, and a method or field getter is `<prefix>_<Type>_<Method>`.
  - It takes its arguments first.
  - It then takes a pointer for each result.
  - It returns a NUL-terminated error message, or NULL if there is no error.
- A string or byte slice is passed as a pointer and a length.
  - An argument is borrowed for the call.
  - A result, and an error message, is allocated with `malloc`, and the caller releases it with `<prefix>_free`.
- A handle is a `uintptr_t` that the caller treats as opaque, and releases with `<prefix>_<Type>_free`.
- A callback is a C function pointer together with a `void *` for its data. It borrows its string and byte arguments for the call.
- A panic or exception of the callee is returned as an error, wherever the callee language allows it.

Each callee language fits this contract as follows.

| | Go | Rust | Lean 4 |
| --- | --- | --- | --- |
| Handle | `runtime/cgo.Handle` | `Box::into_raw` of a `RefCell` of the value, as `usize` | the `lean_object *`, owning one reference |
| Allocation of results | `C.malloc` | `malloc`, declared in the C export, which then needs no crate `libc`. `CString::into_raw` cannot be released with `free`. | `malloc` in the C glue |
| Panic | `recover` | `std::panic::catch_unwind` | Not catchable. `panic!` prints and returns the default value. |
| Initialization | none; the Go runtime starts itself | none | required: the runtime and the module initializer |

Lean adds one thing to the contract: an optional `<prefix>_init` C function. The binding calls it once, before the first call, if the callee description says that the callee needs it. Go and Rust do not need it.

### Rust as a callee

**The unit is a library crate.**

- Its public API is what the crate exports from its root. Only the items declared at the root are bound for now, not those of modules or of `pub use`.
- The C export is a crate of its own, with `crate-type = ["staticlib"]`, that depends on the callee crate. This is the counterpart of the main package of Go.
- It is built with `cargo build --release`.
- It exports `#[no_mangle] pub extern "C" fn` functions that follow the contract.

**Reading the crate.** The candidates:

- **rustdoc JSON (recommended).**
  - Run `cargo +nightly rustdoc --lib -- -Z unstable-options --output-format json`. It writes `target/doc/<crate>.json`.
  - What needs nightly is `-Z unstable-options`: every `-Z` flag is accepted only by a nightly compiler. `--output-format` itself exists on stable, but takes only `html` there, and `json` needs `-Z unstable-options`. The rest of the command, `cargo rustdoc`, `--lib` and the arguments after `--`, works on stable. Newer versions of Cargo also have an `--output-format json` of `cargo rustdoc` itself, which is unstable as well and needs `-Z unstable-options` on nightly. Check whether this has changed when the extractor is written.
  - It gives the public API after rustc has resolved it: paths, re-exports, generics, the signatures with their types, and the docs.
  - It needs a nightly toolchain, pinned by date, such as `+nightly-2026-11-01`. Its format changes between versions, which the field `format_version` tells apart.
  - The extractor is written in Go. It runs `cargo` and reads the JSON with types of its own that cover only what it needs: the items that are public, structs, impls, the signatures of functions and methods, their docs, and the types in them (`primitive`, `resolved_path`, `borrowed_ref`, `slice`, `impl_trait` and so on). Rust has the crate `rustdoc-types` that defines the whole format, but with one pinned version, defining this part in Go is about as much work, and it keeps the extractor in the same program as the generators.
  - `encoding/json` ignores fields that it does not know, so a change of the format would go unnoticed. The extractor therefore refuses JSON whose `format_version` is not the one it was written for, and a test on a fixture crate covers the rest.
- **`syn`.**
  - It parses the source alone, and it is written in Rust.
  - It sees no macro expansion and no type resolution, and it cannot follow `pub use` across modules without extra work.
  - It is enough only for a first trial on a simple crate.
- **The `ra_ap_*` crates of rust-analyzer.** Complete, but heavy, and their API is unstable. Not worth it here.
- **tree-sitter from Go.** Syntax only, with the same limits as `syn`. Not worth it either.

**What maps to what.**

| Rust | Kind |
| --- | --- |
| `bool`, `i8`–`i64`, `u8`–`u64`, `isize`, `usize`, `f32`, `f64` | scalars; `isize` and `usize` widened to 64 bits, as `int` and `uint` of Go are |
| `&str` and `String` as an argument; `String` as a result | string |
| `&[u8]` and `Vec<u8>` as an argument; `Vec<u8>` as a result | bytes |
| a `pub struct` of the crate, as `T`, `&T` or `&mut T` | handle |
| `impl FnMut(...)`, `&mut dyn FnMut(...)` | callback |
| `Result<T, E>` with `E: Display` | the error, its message from `to_string` |

**Points that Go does not have.**

- *`&self` against `&mut self`.* The caller can call through a handle from anywhere, so the C export cannot prove the exclusive borrow that `&mut self` needs. It holds the value in a `RefCell`, and returns an error when the borrow fails. A getter of a field has no error in the contract, and aborts.
- *Panics.* Any function may panic, so each returns an error, whether it returns a `Result` or not. The C export sets a panic hook that prints nothing of a panic that it returns as an error, and leaves the others to the hook that was set before.
- *Methods that take `self`.* These consume the handle. Bind them only when the binding can mark the handle as used up, or skip them at first.
- *Results that borrow from the receiver* (`&str`, `&[u8]`, `&T`). Copy strings and bytes. Skip the others.
- *`Send` and `Sync`.* rustdoc JSON shows whether a type implements them, as an auto-trait impl. The callee description can carry that, so that a binding of Rust may make a handle `Send` when the value is. The bindings make every handle not `Send` now.
- *Not supported at first:* generics, traits, enums, `Option`, `async`.
- *Linking.* A caller can link at most one Rust staticlib, as each one carries the standard library and the two would clash. The same holds for two c-archives of Go.

The bindings of Go and of Lean are of use against the C export of Rust. That of Rust is not, as a caller of Rust links a callee of Rust directly.

### Go as a caller

The binding is a Go file that calls the C export through cgo, for a callee of Rust now, and for one of Lean later. It is written by `caller_go.go`. A callee of Go is refused: a caller of Go imports it directly, and the two Go runtimes of a program and of a c-archive in it would clash.

**What maps to what.**

| Kind | Go |
| --- | --- |
| scalars | `bool`, `int8`–`int64`, `uint8`–`uint64`, `float32`, `float64` |
| string | `string` |
| bytes | `[]byte` |
| handle | `*T`, a struct that holds the handle, with the methods, a getter for each field, and `Close`, which releases it |
| callback | `func(...)` |
| the error | a last result of type `error` |

**How the binding deals with what is particular to Go.**

- *Names.* A `goName`, next to `rustName` and `leanName`, makes exported names: `new_counter` becomes `NewCounter`. Names that clash in Go are told apart with an underscore after the later one: types come first, then functions; and in a type, `Close`, then methods, then getters.
- *Callbacks.* C cannot call a Go closure. The binding passes a function that it exports with `//export` as the C function, and a `runtime/cgo.Handle` of the closure as its data. A file with `//export` may have only declarations in its preamble, and `static inline` functions, so the binding declares the C functions itself.
- *Pointers.* Go checks and moves what it takes for a pointer, so the binding declares some parameters with other types than the contract has, of the same ABI. Bytes are `char *`, as cgo looks for Go pointers in the whole object that a `void *` points into. A pointer that a callback gets is `uintptr_t`, as Rust gives an empty string the address 1, and the Go runtime stops the program if it finds such an address in a pointer on a stack that it copies. The test has an empty string in a callback that grows the stack, but it passes with a pointer too, as the pointer is not live then.
- *Panics in a callback.* A panic must not unwind through the frames of the callee. The exported function recovers it, does not call the closure again, and the binding panics with it again once the call returns, after it releases the results. `runtime.Goexit` cannot be recovered, so a callback is not to call it.
- *Releasing handles.* `Close` is explicit. A callback that closes a handle of the call would free a value that is borrowed, so a handle counts the calls with callbacks that use it, and `Close` panics during one. Using a closed handle panics too. A cleanup by the garbage collector would run on another thread, which is not safe for a value that is not `Send`, so there is none until the description tells what is `Send`.
- *Threads.* A goroutine may move between threads from one call to the next, so even calls from one goroutine can reach a value from several threads. This is not safe for a value that is not `Send`, and the `RefCell` of a handle does not guard against two goroutines at once. The binding only documents that a handle is for one goroutine at a time, and, for a value that is not `Send`, one that has called `runtime.LockOSThread`.
- *Linking.* The binding names the library with `#cgo LDFLAGS: -l<name>`, and leaves the directory to the caller, as the binding of Rust does. It also names the system libraries that the standard library of Rust needs, which differ by platform, in `goSystemLibs`: `cargo rustc -- --print native-static-libs` lists them, and the list may change with the version of Rust. Those that the callee itself needs are left to the caller, with the directory.
- *Windows.* cgo links with MinGW gcc, so the C export is built for `x86_64-pc-windows-gnu`.

### Lean 4 as a callee

**The unit is a module of a `lean_lib`, with the namespace it declares.** It can also be a list of modules.

The C export has two parts, the mirror image of the binding of Lean:

- **A .lean file** with an `@[export <prefix>_lean_<Function>]` definition for each function. These definitions give the functions C names, but in Lean's own ABI, which passes `lean_object *`.
- **A .c file of C glue.** It defines the C functions of the contract on top of those, converting between C values and Lean objects. For example, it runs an `IO` action with `lean_io_mk_world()`, checks the result with `lean_io_result_is_ok`, and turns `IO.Error` into the error message by calling `toString` through one more exported definition.

Lake builds the library as a static library through the facet `static` of the `lean_lib`. The caller links that, the C glue, and the static libraries of the Lean runtime from the toolchain's `lib/lean`.

**Initialization.** Before the first call, `<prefix>_init` calls the following, in this order:

1. `lean_initialize_runtime_module()`
2. the module's initializer, `initialize_<module>(builtin, lean_io_mk_world())`. Its exact name follows Lean's mangling of the module name, so take it from the C that Lean generates.
3. `lean_io_mark_end_initialization()`

A thread that Lean did not start must also call `lean_initialize_thread()` before it calls in.

**Reading the module has to be done in Lean.** Parsing the `.lean` source does not give the types of the functions, for these reasons:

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

**What maps to what.**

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

**Points that Go does not have.**

- *`Nat` and `Int`* are arbitrary-precision. Skip them at first. Later, bind them as 64-bit integers, with an error when a value does not fit.
- *A callback* is a C function pointer and its data, wrapped as a Lean closure.
  - The C glue needs an external class whose finalizer does nothing, as the data stays the caller's.
  - It also needs a closure built with `lean_alloc_closure` that calls the pointer.
- *Panics* of Lean are not errors, as the table of the contract says. Document this rather than work around it.
- *Universe-polymorphic, implicit and instance arguments* are not supported, other than instance arguments that the extractor can fill in for a concrete type. Skip such functions at first.

### The callee description

The callee description is the model `api` with the Go taken out. It describes only what crosses the C ABI, and the names that the generators need.

```json
{
  "version": 1,
  "callee": {"language": "go", "package": "github.com/knaka/src/go/gmast", "name": "gmast"},
  "prefix": "gmast",
  "windowsMaxStackSize": 67108864,
  "init": false,
  "handles": [
    {"name": "Document", "doc": "...", "cName": "gmast_Document",
     "fields": [], "methods": [{"name": "Count", "...": "..."}]}
  ],
  "funcs": [
    {"name": "New", "doc": "...", "cName": "gmast_New",
     "params": [{"name": "path", "type": {"kind": "string"}}],
     "results": [{"kind": "handle", "handle": "Document", "cexport": {"pointer": true}}],
     "returnsError": true}
  ]
}
```

- **Types.** A `type` is `{"kind": "scalar", "scalar": "i64"}`, or one of `string`, `bytes`, `{"kind": "handle", "handle": "<name>"}` and `{"kind": "callback", "params": [...]}`.
  - Scalars are named by width (`bool`, `i8`–`i64`, `u8`–`u64`, `f32`, `f64`), not by the type of any language.
  - Each generator maps those names to its own types, with the tables `cScalarTypes`, `goScalarTypes` and `leanScalars`, keyed by these names.
- **Names.** `name` is the name as the callee spells it: `PascalCase` in Go, `snake_case` in Rust, `lowerCamelCase` in Lean.
  - The binding generators convert it, so `rustName` and `leanName` have to split words at both case changes and underscores.
  - `cName` is given in the description, so that no generator derives the C names on its own.
- **`cexport`.** This holds what only the generator of the C export of the callee's language needs. It is named after what reads it, so that it is plain that the binding generators never read it.
  - It is not only at the top: an object of the description may have one of its own, as a function, a parameter or a type does. A handle of `*T` in Go, for example, is `{"kind": "handle", "handle": "Counter", "cexport": {"pointer": true}}`.
  - For Go: on each type, whether a handle is of `T` or `*T`, as `pointer`, and the Go type of a scalar where it is not the one of its width, as `goType`: `int` and `uint` are `i64` and `u64`, but not `int64` and `uint64`. Nothing at the top, as `callee.package` is the import path.
  - For Rust: the name of the Cargo package at the top, as `cargoPackage`; on each function, `receiverRef`, `&` or `&mut`, and `returnsResult`; and on each type, `rustType` for `isize` and `usize`, and `ref`, `&` or `&mut`, for a parameter that is a reference, as `&str` and not `String`.
  - For Lean: the full constant names, whether a function is in `IO`, and the module initializer.
- **`windowsMaxStackSize`.** The largest stack, in bytes, that a thread may have to call the C export on Windows, as the runtime of the callee requires: 64 MiB for Go, which refuses larger ones. The binding of Lean makes the stack of `main` smaller to fit it. Left out for no limit.
- **Version.** `version` changes whenever the format changes incompatibly, and the generators refuse a version they do not know.
- **Reading.** `readCalleeDescription` refuses a description of another version, with a field that it does not know, or with a type that the generators could not write code of: an unknown kind or scalar, a handle type that the description does not have, or a callback anywhere but as a parameter. A field that it does not know may be one that a newer version added, or a mistake of an edit.
- **What is implemented.** The types are in `description.go`, and `describe` makes the description from the model `api`. `init` is not there yet: it is added with Lean, and a description without it reads as one with `init` false.

The extractors are in the same program as the generators, and pass the description in memory. crossbind can also write it to a JSON file with an option, for these uses:

- A file is easy to inspect, in tests and in debugging.
- It can be kept in the repository next to the generated code, to review changes of an API.
- incbuild can check whether it is up to date, as it checks the other files.

Two options deal with the file, one for each direction:

- `--callee-description-output <file>` writes the description that the extractor gives. It goes with any callee option.
- `--callee-description-input <file>` reads a description in place of a callee. It is one more of the callee options, of which exactly one is given.

A single option whose meaning depended on whether a callee option is given would overwrite a file meant to be read, as soon as a callee option were left on the command line, and would hide from incbuild whether the file is an input or an output.

### Why the generators of the C exports stay in Go

The generator of the C export of Rust writes Rust, and that of Lean writes Lean and C. They are still written in Go, with the other generators, for these reasons:

- **One place for the patterns.** A C export and the bindings that call it are written in pairs: the out parameters, the trampolines, the release of results. Keeping both sides in one program keeps the pairs together, and lets one test build a callee, a C export and a binding together, as the tests in `callee_go_test.go` do now.
- **The Go program already writes these languages.** It writes Rust and Lean and C for the bindings, with its template helpers.
- **The script of Lean stays small.** It only prints what the module declares. It depends on the internals of Lean, which change with each version. Keeping it small keeps those updates small.

So crossbind is one command, written in Go, for every callee language. What reads Rust and Lean is the user's own toolchain, which crossbind runs; nothing else has to be installed. This fits the plan to move crossbind into a repository of its own.

### Options

The options fall into three groups:

- **The input: exactly one.** An option that names the callee: `--go-callee-package`, `--rust-callee-crate` and `--callee-description-input` now, and `--lean-callee-module` to come. `--lean-callee-module` may be repeated, but it is still the one input.
- **The outputs: any number, none included.** `--cexport-output-dir`, `--go-binding-output`, `--rust-binding-output`, `--lean-binding-output` and `--callee-description-output`. Only what is given is written. With none, crossbind only reads the callee, failing if it cannot and warning of what it skips, which checks the callee without writing anything.
- **The modifiers.** `--cexport-symbol-prefix`, `--rust-binding-link-name`, `--lean-binding-c-output` and `--lean-binding-namespace` adjust an input or an output, and have defaults. The one exception is `--rust-binding-link-name`: its default is the name of the directory of the C export, so it is required with `--rust-binding-output` but without `--cexport-output-dir`. `--go-binding-link-name` works the same way, and `--go-binding-package-name` names the package of the binding of Go, after the callee by default.

With `--callee-description-input`, the C names are already in the description, as `cName`, so `--cexport-symbol-prefix` is refused there rather than ignored.

Each callee language names its callee in its own unit, so each has an option of its own, named with the language first, as the options of the bindings are: `--rust-binding-output`, `--lean-binding-output`. The option tells crossbind the language, so no option such as `--callee-language` is needed, and exactly one of them is given. `--help` lists the options of each language together, as it sorts them by name.

| Callee | Option | Value |
| --- | --- | --- |
| Go | `--go-callee-package` | a pattern as `go build` takes it, such as `./go/gmast/` |
| Rust | `--rust-callee-crate` | the directory of the Cargo package that holds the library crate, where its `Cargo.toml` is, passed to `cargo rustdoc --manifest-path` |
| Lean | `--lean-callee-module` | a module name, such as `LGmastGen.Gmast`; may be given more than once |

- In Cargo's terms, a package is what one `Cargo.toml` describes, and its library target is a crate. Only a library crate can be bound, so `crate` needs no `lib` before it.
- A `lean_lib` is a grouping of Lake's configuration. `lake env` and `import` deal in module names, so the option names modules. The Lake project is the one of the current directory. `--lean-callee-project <dir>` can be added if another one has to be named.

The C export is named by one option for every language, `--cexport-output-dir`, as its files differ by language: `main.go` for Go, a crate of `Cargo.toml` and `src/lib.rs` for Rust, and a `.lean` file with a `.c` file for Lean. The names of the files are fixed for each language. The directory holds only what crossbind writes. crossbind writes only those files and removes nothing else. Two points remain for the languages to come:

- For Rust, crossbind generates the `Cargo.toml` of the C export, over any that is there, as a workspace of its own. A user may want to edit it, to make the crate a member of a workspace or to set its features. Either crossbind leaves an existing `Cargo.toml` as it is, or it takes what it needs from options.
- For Lean, the path of the `.lean` file decides its module name, so the directory has to be under the `srcDir` of a `lean_lib`, and the fixed file name becomes the last part of the module name.

### Order of work

1. [x] **Define the callee description in Go** as types with JSON tags.
   - Make the binding generators read only it, and have `load` convert its model into it.
   - The generated files must stay byte-identical. Check this with the tests.
2. [x] **Move the Go-only parts into `cexport`.**
   - Make the C export of Go read them from there.
   - Add `--callee-description-input`, to read the description instead of a package, refusing a version it does not know. `--callee-description-output`, which writes it as JSON, came with step 1.
   - Test a round trip through the file.
3. [x] **Add Rust.**
   - The extractor in Go, which runs `cargo +nightly-<date> rustdoc` and reads its JSON.
   - The generator of the C export of Rust.
   - A fixture crate, and a test with a binding of Lean.
4. [x] **Add Go as a caller, for the callee of Rust.**
   - The generator of the binding of Go, in `caller_go.go`, with `goName`, and the options `--go-binding-output`, `--go-binding-link-name` and `--go-binding-package-name`.
   - A refusal of `--go-binding-output` for a callee of Go.
   - A caller in `testdata/caller/go`, and a test of it with the fixture crate of Rust.
5. [ ] **Add Lean as a callee.**
   - The script `Extract.lean`, embedded in crossbind, and the extractor in Go that runs it with `lake env lean --run` and reads its JSON.
   - The generator of the C export of Lean, with the `<prefix>_init` of the contract and its call from the bindings.
   - A fixture library, and tests with the bindings of Rust and of Go.

### Open questions

- Whether the callee of Rust should be a whole crate or a module path inside it. The path of a module could limit what is bound, as the namespace does for Lean.
- Whether the nightly toolchain that rustdoc JSON needs should be an option. It is pinned for now by `rustdocToolchain` in `callee_rust.go`, next to the `format_version` that it writes, and `.mise.toml` installs the same one for the tests: the three change together. The callee's own `rust-toolchain.toml` and `rust-version` stay as they are, as `+nightly-<date>` overrides them for this one command.
- Which versions of Lean the script supports, and how to test them. The metaprogramming API of Lean changes between versions, so the script may need to differ by version, chosen from the callee's `lean-toolchain`.
- Whether `lake env lean --run` imports the modules of the callee as expected, and is quick enough. Not tried yet. If it is not, crossbind can build the script as a `lean_exe` in a temporary Lake package that requires the callee, with the callee's toolchain.
- Whether the bindings should call `<prefix>_init` lazily on the first call, or have the caller call it.
- Whether to add a static mode that reads a restricted subset of Rust or Lean, without macros and without types left to inference, with no toolchain. Not planned, for these reasons:
  - It saves little. Building the callee and its C export needs `cargo` or `lake` anyway, so the toolchain is there. For Rust it would only avoid nightly.
  - It can miss things silently. Without name resolution it cannot see, for example, that `type Result<T> = std::result::Result<T, MyError>;` makes a function return an error, and it must detect and warn of whatever is outside the subset. Compiling the C export catches types that it read wrongly, but not functions that it missed.
  - Go has no parser for these languages. Rust would need tree-sitter through cgo. Lean would need a parser written by hand, and its subset would leave out most of idiomatic Lean: implicit arguments, `variable`, `notation`.
  - Two modes double the upkeep and the tests, and could give different results for the same callee.
- If nightly turns out to be a problem for Rust, the way out is an opt-in in the callee rather than a static mode, as UniFFI does: an attribute macro, such as `#[crossbind::export]`, generates the C ABI functions at compile time and embeds the metadata of the API in the built library, which crossbind then reads. This works on stable, and the compiler decides what is bound. But the callee has to depend on a crate of crossbind and mark what it exports, unlike now, where a library is bound as it is.
- Whether the bindings should mark handles `Send` from the information of a callee of Rust.
- How to link a callee of Rust into a caller of Lean on Windows. The standard library of Rust needs `ntdll`, for `NtReadFile` and others, and `synchronization`, for `WaitOnAddress` and others. The toolchain of Lean has an import library of neither, so `-lntdll` alone finds nothing. The import libraries of another MinGW might do, named by their paths in `moreLinkArgs`. Not tried yet, and the test is skipped on Windows.
