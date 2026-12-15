# Design

How crossbind works, and why it is made as it is, with what was considered and not taken. How to build and test it is in [DEVELOPMENT.md](../DEVELOPMENT.md), and how to use it in [README.md](../README.md), whose terms, such as *callee* and *C export*, are used here. Lean 4 as a callee is planned in [plan-lean-callee.md](plan-lean-callee.md).

## Overview

crossbind is one program, in two halves that meet in the *callee description*:

- An **extractor** for each callee language reads the callee and makes the description of its API.
- The **generators** write the C export and the bindings from the description alone. The bindings depend only on the C functions of the C export, and on the shape of each value as it crosses the C ABI, so one generator of bindings serves callees of every language.

The steps:

1. The extractor makes the description:
   - For Go, `loadGo` (`callee_go.go`) reads the package with `golang.org/x/tools/go/packages` and turns what can be bound into the model `api` (`api.go`), which it has `describe` (`description.go`) turn into the description. The model carries types of Go, which only these two and nothing else read.
   - For Rust, `loadRust` (`callee_rust.go`) makes the description directly.
   - `readCalleeDescription` (`description.go`) reads one from a file instead.
2. `generateGoCExport` (`callee_go_cexport.go`) or `generateRustCExport` (`callee_rust_cexport.go`) writes the C export.
3. `generateGoBinding` (`caller_go.go`), `generateRustBinding` (`caller_rust.go`) and `generateLeanBinding` (`caller_lean.go`) write the bindings.

`Execute` (`crossbind.go`) runs the steps, and the command `cmd/crossbind` parses the options and calls it.

## The C ABI contract

Every C export provides the C functions that the bindings call, in the same shapes whatever the language of the callee:

- A function is `<prefix>_<Function>`, and a method or field getter is `<prefix>_<Type>_<Method>`.
  - It takes its arguments first.
  - It then takes a pointer for each result.
  - It returns a NUL-terminated error message, or NULL if there is no error. A function that cannot fail, and a getter, return nothing.
- A string or byte slice is passed as a pointer and a length.
  - An argument is borrowed for the call.
  - A result, and an error message, is allocated with `malloc`, and the caller releases it with `<prefix>_free`.
- A handle is a `uintptr_t` that the caller treats as opaque, and releases with `<prefix>_<Type>_free`.
- A callback is a C function pointer together with a `void *` for its data. It borrows its string and byte arguments for the call.
- A panic or exception of the callee is returned as an error, wherever the callee language allows it.

Each callee language fits this contract as follows.

| | Go | Rust |
| --- | --- | --- |
| Handle | `runtime/cgo.Handle` | `Box::into_raw` of a `RefCell` of the value, as `usize` |
| Allocation of results | `C.malloc` | `malloc`, declared in the C export, which then needs no crate `libc`. `CString::into_raw` cannot be released with `free`. |
| Panic | `recover`, in a function that returns an error; another aborts the program | `std::panic::catch_unwind`, in every function |
| Initialization | none; the Go runtime starts itself | none |

A program can link at most one C export of Go, as each carries the Go runtime, and one of Rust, as each carries the standard library of Rust.

## The callee description

The description holds only what crosses the C ABI, and the names that the generators need.

```json
{
  "version": 1,
  "callee": {"language": "go", "package": "github.com/knaka/src/go/gmast", "name": "gmast"},
  "prefix": "gmast",
  "windowsMaxStackSize": 67108864,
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
- **Names.** `name` is the name as the callee spells it: `PascalCase` in Go, `snake_case` in Rust.
  - The binding generators convert it, with `goName`, `rustName` and `leanName`.
  - `cName` is given in the description, so that no generator derives the C names on its own.
- **`cexport`.** This holds what only the generator of the C export of the callee's language needs. It is named after what reads it, so that it is plain that the binding generators never read it.
  - It is not only at the top: an object of the description may have one of its own, as a function or a type does.
  - For Go: on each type, whether a handle is of `T` or `*T`, as `pointer`, and the Go type of a scalar where it is not the one of its width, as `goType`: `int` and `uint` are `i64` and `u64`, but not `int64` and `uint64`. Nothing at the top, as `callee.package` is the import path.
  - For Rust: the name of the Cargo package at the top, as `cargoPackage`; on each function, `receiverRef`, `&` or `&mut`, and `returnsResult`; and on each type, `rustType` for `isize` and `usize`, and `ref`, `&` or `&mut`, for a parameter that is a reference, as `&str` and not `String`.
- **`windowsMaxStackSize`.** The largest stack, in bytes, that a thread may have to call the C export on Windows, as the runtime of the callee requires: 64 MiB for Go, which refuses larger ones. The binding of Lean makes the stack of `main` smaller to fit it. Left out for no limit.
- **Version.** `version` changes whenever the format changes incompatibly, and crossbind refuses a version it does not know.
- **Reading.** `readCalleeDescription` also refuses a field that it does not know, which may be one that a newer version added, or a mistake of an edit, and a type that the generators could not write code of: an unknown kind or scalar, a handle type that the description does not have, or a callback anywhere but as a parameter.

The description passes from the extractors to the generators in memory. It can also be written to a file and read from one, for these uses:

- A file is easy to inspect, in tests and in debugging.
- It can be kept in the repository next to the generated code, to review changes of an API.
- incbuild can check whether it is up to date, as it checks the other files.

**Not taken: one option for both directions.** An option whose meaning depended on whether a callee option is given would overwrite a file meant to be read, as soon as a callee option were left on the command line, and would hide from incbuild whether the file is an input or an output. So there are two, `--callee-description-output` and `--callee-description-input`.

## Why every generator is in Go

The C export of Rust is Rust, but its generator is written in Go, with the others, for these reasons:

- **One place for the patterns.** A C export and the bindings that call it are written in pairs: the out parameters, the trampolines, the release of results. Keeping both sides in one program keeps the pairs together, and lets one test build a callee, a C export and a binding together.
- **The Go program writes these languages anyway.** It writes Rust, Lean and C for the bindings, with its template helpers.

So crossbind is one command for every callee language. What reads a callee that is not of Go is the toolchain of the user's environment, which crossbind runs and whose JSON it reads; nothing else of crossbind has to be installed.

## Rust as a callee

**The unit is a library crate.** Its public API is what the crate exports from its root. Only the items declared at the root are bound for now, not those of modules or of `pub use`.

**The C export is a crate of its own**, with `crate-type = ["staticlib"]`, that depends on the callee crate by its path and exports `#[no_mangle] pub extern "C" fn` functions that follow the contract. It is the counterpart of the main package of Go. Its `Cargo.toml` makes it a workspace of its own, so that no `Cargo.toml` around it takes it as a member.

### Reading the crate: rustdoc JSON

crossbind runs `cargo +nightly-<date> rustdoc --lib -- -Z unstable-options --output-format json`, and reads the `target/doc/<crate>.json` that it writes.

- It gives the public API after rustc has resolved it: paths, re-exports, generics, the signatures with their types, and the docs.
- It needs nightly, as `json` needs `-Z unstable-options`, and every `-Z` flag is accepted only by a nightly compiler. The callee's own `rust-toolchain.toml` and `rust-version` stay as they are, as `+nightly-<date>` overrides them for this one command. The C export is built with a stable toolchain.
- Its format changes between versions, which the field `format_version` tells apart. So the toolchain is pinned by date, and the extractor refuses JSON of another `format_version`: `encoding/json` ignores fields that it does not know, so a change of the format would otherwise go unnoticed.
- The extractor has types of its own that cover only the parts of the JSON that it needs. The crate `rustdoc-types` defines the whole format, but with one pinned version, defining this part in Go is about as much work, and it keeps the extractor in the same program as the generators.

**Not taken:**

- **`syn`**, which parses the source alone. It sees no macro expansion and no type resolution, and cannot follow `pub use` across modules without extra work.
- **The `ra_ap_*` crates of rust-analyzer.** Complete, but heavy, and their API is unstable.
- **tree-sitter from Go.** Syntax only, with the same limits as `syn`.
- **A static mode**, which would read a restricted subset of Rust, without macros and without types left to inference, with no toolchain:
  - It saves little. Building the callee and its C export needs `cargo` anyway. It would only avoid nightly.
  - It can miss things silently. Without name resolution it cannot see, for example, that `type Result<T> = std::result::Result<T, MyError>;` makes a function return an error. Compiling the C export catches types that it read wrongly, but not functions that it missed.
  - Go has no parser of Rust, but for tree-sitter through cgo.
  - Two modes double the upkeep and the tests, and could give different results for the same callee.

If nightly turns out to be a problem, the way out is an opt-in in the callee rather than a static mode, as UniFFI does: an attribute macro, such as `#[crossbind::export]`, generates the C ABI functions at compile time and embeds the metadata of the API in the built library, which crossbind then reads. This works on stable, and the compiler decides what is bound. But the callee has to depend on a crate of crossbind and mark what it exports, unlike now, where a library is bound as it is.

### What maps to what

| Rust | Kind |
| --- | --- |
| `bool`, `i8`–`i64`, `u8`–`u64`, `isize`, `usize`, `f32`, `f64` | scalars; `isize` and `usize` widened to 64 bits, as `int` and `uint` of Go are |
| `&str` and `String` as an argument; `String` as a result | string |
| `&[u8]` and `Vec<u8>` as an argument; `Vec<u8>` as a result | bytes |
| a `pub struct` of the crate, as `&T` or `&mut T` as an argument; as `T` as a result | handle |
| `impl Fn`, `FnMut` or `FnOnce`, `&dyn Fn`, `&mut dyn FnMut` as an argument | callback |
| `Result<T, E>` with `E: Display` | the error, its message from `to_string` |

### What is particular to Rust

- *`&self` against `&mut self`.* The caller can call through a handle from anywhere, so the C export cannot prove the exclusive borrow that `&mut self` needs. It holds the value in a `RefCell`, and returns an error when the borrow fails. A getter of a field has no error in the contract, and aborts.
- *Panics.* Any function may panic, so each returns an error, whether it returns a `Result` or not. The C export sets a panic hook that prints nothing of a panic that it returns as an error, and leaves the others to the hook that was set before.
- *Not bound:* methods that take `self`, as they consume the handle, which a binding would have to mark as used up; results that borrow, as `&str` or `&T`; generics, traits, enums, `Option` and `async`.

The binding of Rust is of no use against the C export of Rust, as a caller of Rust links a callee of Rust directly.

## Go as a caller

The binding is a Go file that calls the C export through cgo. One of a callee of Go is refused: a caller of Go imports the package directly, and the two Go runtimes of a program and of a c-archive in it would clash.

| Kind | Go |
| --- | --- |
| scalars | `bool`, `int8`–`int64`, `uint8`–`uint64`, `float32`, `float64` |
| string | `string` |
| bytes | `[]byte` |
| handle | `*T`, a struct that holds the handle, with the methods, a getter for each field, and `Close`, which releases it |
| callback | `func(...)` |
| the error | a last result of type `error` |

- *Names.* Names that clash in Go are told apart with an underscore after the later one: types come first, then functions; and in a type, `Close`, then methods, then getters.
- *Callbacks.* C cannot call a Go closure. The binding passes a function that it exports with `//export` as the C function, and a `runtime/cgo.Handle` of the closure as its data. A file with `//export` may have only declarations in its preamble, and `static inline` functions, so the binding declares the C functions itself.
- *Pointers.* Go checks and moves what it takes for a pointer, so the binding declares some parameters with other types than the contract has, of the same ABI.
  - Bytes are `char *`, as cgo looks for Go pointers in the whole object that a `void *` points into.
  - A pointer that a callback gets is `uintptr_t`, as Rust gives an empty string the address 1, and the Go runtime stops the program if it finds such an address in a pointer on a stack that it copies. The test has an empty string in a callback that grows the stack, but it passes with a pointer too, as the pointer is not live then.
- *Panics in a callback.* A panic must not unwind through the frames of the callee. The exported function recovers it and does not call the closure again, and the binding panics with it again once the call returns, after it releases the results. `runtime.Goexit` cannot be recovered, so a callback is not to call it.
- *Releasing handles.* `Close` is explicit. A cleanup by the garbage collector would run on another thread, which is not safe for a value that is not `Send`, so there is none until the description tells what is `Send`. Using a closed handle panics. A callback that closes a handle of the call would free a value that is borrowed, so a handle counts the calls with callbacks that use it, and `Close` panics during one.
- *Threads.* A goroutine may move between threads from one call to the next, so even calls from one goroutine can reach a value from several threads. This is not safe for a value that is not `Send`, and the `RefCell` of a handle does not guard against two goroutines at once. The binding only documents that a handle is for one goroutine at a time, and, for a value that is not `Send`, one that has called `runtime.LockOSThread`.
- *Linking.* The binding names the library with `#cgo LDFLAGS: -l<name>`, and leaves its directory to the caller, as the binding of Rust does. It also names the system libraries that the standard library of Rust needs, in `goSystemLibs`. Those that the callee itself needs are left to the caller, with the directory.
- *Windows.* cgo links with MinGW gcc, so the C export of Rust is built for `x86_64-pc-windows-gnu`.

## Options

The options fall into three groups:

- **The input: exactly one.** An option that names the callee, or `--callee-description-input`.
- **The outputs: any number, none included.** `--cexport-output-dir`, `--callee-description-output`, and one for each binding. Only what is given is written. With none, crossbind only reads the callee, failing if it cannot and warning of what it skips, which checks the callee without writing anything.
- **The modifiers** adjust an input or an output, and have defaults. The exceptions are `--go-binding-link-name` and `--rust-binding-link-name`: their default is the name of the directory of the C export, so each is required with its binding but without `--cexport-output-dir`. `--cexport-symbol-prefix` is refused with `--callee-description-input`, rather than ignored, as the description has the C names already.

Their names are long but plain, as they are written in the configuration of a build and not typed.

**Each callee language has an option of its own**, as each names its callee in its own unit. The option tells crossbind the language, so no option such as `--callee-language` is needed. The language comes first in the name, as in those of the bindings, so that `--help`, which sorts them, lists those of a language together.

| Callee | Option | Value |
| --- | --- | --- |
| Go | `--go-callee-package` | a pattern as `go build` takes it, such as `./go/gmast/` |
| Rust | `--rust-callee-crate` | the directory of the Cargo package that holds the library crate, where its `Cargo.toml` is |

In Cargo's terms, a package is what one `Cargo.toml` describes, and its library target is a crate. Only a library crate can be bound, so `crate` needs no `lib` before it.

**The C export has one option for every language**, `--cexport-output-dir`, a directory, as its files differ by language: `main.go` for Go, and `Cargo.toml` and `src/lib.rs` for Rust. The names of the files are fixed. crossbind writes only those files and removes nothing else.

## Open questions

- Whether the callee of Rust should be a whole crate or a module path inside it, which could limit what is bound.
- Whether the nightly toolchain that rustdoc JSON needs should be an option.
- Whether a user may edit the `Cargo.toml` of the C export of Rust, to make the crate a member of a workspace or to set its features. crossbind writes over it now. Either it leaves an existing one as it is, or it takes what it needs from options.
- Whether to carry in the description which types of Rust are `Send` and `Sync`, which rustdoc JSON shows as auto-trait impls. The binding of Go could then release handles by the garbage collector, and document which are bound to a thread.
- How to link a callee of Rust into a caller of Lean on Windows: [#1](https://github.com/knaka/crossbind/issues/1).
