# crossbind

crossbind lets a program written in one language call a library written in another as if it were a native library of its own. The library is linked into the program as a static library. There is no separate process, no serialization, and no hand-written FFI.

crossbind reads the library's source and generates two pieces of code:

- **The C export**, in the library's language. It exports the library's functions again, as C functions.
- **The binding**, in the program's language. It calls those C functions and offers them as ordinary functions and types of that language.

Calls go through the C ABI, but neither the library nor the program sees it: the C export and the binding hide it between them.

| Library (callee) | Programs (callers) | Status |
|---|---|---|
| Go | Rust, Lean 4 | Experimental |
| Rust | Go, Lean 4 | Experimental; Lean 4 [not on Windows yet](#platforms) |
| Lean 4 | — | Planned |

crossbind is written in Go. It reads a library of Go with Go's own type checker. A library of Rust is read by the rustdoc of your environment, which crossbind runs, and one of Lean is to be read by Lean, with a small script that crossbind carries. How it works and why is in [docs/design.md](docs/design.md), and how to build and test it in [DEVELOPMENT.md](DEVELOPMENT.md).

## Terms

- **Callee**: the library being called.
- **Caller**: the program that calls it.
- **C export**: the code generated in the callee's language that exports the callee's functions as C functions. It is called the *C export* to keep it apart from what the callee already exports in its own language: Go's exported identifiers, Rust's `pub` items, Lean's `export`.
- **Binding**: the code generated in the caller's language that calls the C export.

## Usage

`crossbind` reads a Go package and generates its C export, a `main` package to be built with `go build -buildmode=c-archive`, and its binding in Rust, in Lean 4, or in both. It reads a library crate of Rust in the same way, and generates its binding in Go, in Lean 4, or in both: see [A library in Rust](#a-library-in-rust).

The package is read from source and type-checked with `golang.org/x/tools/go/packages`. It is never built or run by the tool. This is required, not merely convenient: the C export has to exist before the archive can be built, and reflection cannot list a package's functions.

### Requirements

- Go, which `crossbind` uses to load the package, and to build the C export into a static library.
- For a library in Rust: rustup, with the toolchain `nightly-2026-12-01`, as only nightly writes the JSON of rustdoc that crossbind reads, and a stable toolchain, Rust 1.82 or later, to build the C export.
- For a caller in Rust: Rust 1.82 or later. `rustfmt` is optional. If it is on `PATH` and runs, the binding is formatted with it. Otherwise the binding is laid out like rustfmt output, except for long lines.
- For a caller in Go: cgo, and so a C compiler. The binding was tested with Go 1.27.
- For a caller in Lean: Lean 4 with Lake. The binding was tested with Lean v4.36.0.

### Platforms

crossbind is tested on Linux, macOS and Windows, where callers in Rust and in Lean are built against the C export of Go and run. Callers in Go and in Lean are also built against the C export of Rust and run, the one in Lean on Linux and macOS only.

**A library in Rust does not work with a caller in Lean on Windows yet.** The caller does not link: the standard library of Rust needs the system libraries `ntdll` and `synchronization`, and the linker that comes with Lean has neither.

On Windows, a caller in Go of a library in Rust needs the C export to be built for the target `x86_64-pc-windows-gnu`, as with `cargo build --release --target x86_64-pc-windows-gnu`, as cgo links with MinGW gcc.

On Windows, a caller of a library in Go needs more:

- A caller in Rust is to be built for the target `x86_64-pc-windows-gnu`, as with `rustc --target x86_64-pc-windows-gnu` or `cargo build --target x86_64-pc-windows-gnu`, which links it with the MinGW linker. cgo builds the C export with MinGW gcc, and the C export registers the start of the Go runtime in `.ctors`, which the MSVC CRT does not run: a caller linked with the MSVC linker hangs at its first call into Go.
- A caller in Lean is to have no thread whose stack is larger than 64 MiB, which the Go runtime refuses with the fatal error `bad g0 stack`, in `runtime.minit`. leanc links an executable with a stack of 100 MiB, which the thread that starts the Go runtime gets. Link the executable with a stack of 64 MiB, in `lakefile.lean`:

  ```lean
  lean_exe caller where
    -- leanc puts its own `--stack` after this one, so the size is passed to the COFF linker of lld.
    moreLinkArgs := if Platform.isWindows then #["-Wl,-Xlink=-stack:67108864"] else #[]
  ```

  Lean also runs `main` on a thread of its own with a stack of 1 GiB. The C glue makes it 32 MiB before `main`, by setting the environment variable `LEAN_STACK_SIZE_KB` to `32768` unless it is set already, which the processes that the caller starts inherit. If you set it yourself, keep it at 32768 or less, as Lean adds a little to it.

### Install

```sh
go install github.com/knaka/crossbind/cmd/crossbind@latest
```

Or, to install it for a project with [mise](https://mise.jdx.dev/), add it to `mise.toml` and run `mise install`:

```toml
[tools]
"packslip:github.com/knaka/crossbind" = "latest"
```

The [packslip backend](https://mise.jdx.dev/dev-tools/backends/packslip.html) downloads the binary of the [release](https://github.com/knaka/crossbind/releases) and verifies its signature. There are binaries for Linux and macOS on x86-64 and Arm64, and for Windows on x86-64. By default, mise passes over a release for its first 24 hours with `"latest"`; give the version, as `"0.9.1"`, to install it earlier.

### Example

Take a Go package:

```go
// Package counter counts.
package counter

import "errors"

// Counter counts.
type Counter struct {
	Name  string
	Total int
}

// New returns a counter named name.
func New(name string) *Counter {
	return &Counter{Name: name}
}

// Add adds n, and fails for a negative n.
func (c *Counter) Add(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("negative")
	}
	c.Total += n
	return c.Total, nil
}

// Each calls cb times times, with the index and the name.
func (c *Counter) Each(times int, cb func(i int, name string)) {
	for i := range times {
		cb(i, c.Name)
	}
}
```

Generate the C export and the binding, then build the C export into a static library:

```sh
crossbind \
  --go-callee-package ./counter \
  --cexport-output-dir ./cexport/counter \
  --rust-binding-output ./src/counter.rs

go build -buildmode=c-archive -o ./build/libcounter.a ./cexport/counter
```

The program in Rust then uses the package as a module of its own:

```rust
mod counter;

fn main() -> Result<(), counter::Error> {
    let c = counter::new("apples");
    c.add(3)?;
    assert_eq!(c.total(), 3);
    assert_eq!(c.add(-1).unwrap_err().to_string(), "negative");
    c.each(2, |i, name| println!("{i}: {name}"));
    Ok(())
}
```

Link it against the library. With rustc:

```sh
rustc --edition 2021 -L native=./build src/main.rs
```

With Cargo, add a build script:

```rust
// build.rs
fn main() {
    println!("cargo:rustc-link-search=native=build");
    println!("cargo:rerun-if-changed=build/libcounter.a");
}
```

The binding declares the library with `#[link(name = "counter", kind = "static")]`, so nothing else is needed.

#### Lean

Generate the binding in Lean instead, or as well, with `--lean-binding-output`:

```sh
crossbind \
  --go-callee-package ./counter \
  --cexport-output-dir ./cexport/counter \
  --lean-binding-output ./Counter.lean
```

Lean calls C only through functions that take and return Lean objects, so the binding is two files: `Counter.lean`, which declares the functions in the namespace `Counter`, and `Counter.c`, the C glue that converts between Lean objects and C values. Every function is in `IO`:

```lean
import Counter

def main : IO Unit := do
  let c ← Counter.new "apples"
  discard <| c.add 3
  IO.println (← c.total)
  try discard <| c.add (-1) catch err => IO.println err
  c.each 2 fun i name => IO.println s!"{i}: {name}"
```

In `lakefile.lean`, compile the C glue with `leanc` and link it and the library into the executable. A Lake executable can import the binding's module only from a library:

```lean
input_file libcounter where
  path := "build/libcounter.a"

target counterGlue pkg : System.FilePath := do
  let srcJob ← inputTextFile <| pkg.dir / "Counter.c"
  buildO (pkg.buildDir / "c" / "Counter.o") srcJob #[] #["-fPIC"] (← getLeanc)

lean_lib Counter

@[default_target]
lean_exe demo where
  root := `Main
  moreLinkObjs := #[counterGlue, libcounter]
```

Because the library is an `input_file`, Lake links the executable again when the library changes.

### Options

| Option | Meaning |
|---|---|
| `--go-callee-package <pattern>` | The Go package to bind, as `go build` takes it. |
| `--rust-callee-crate <dir>` | The directory of the Cargo package, where its `Cargo.toml` is, whose library crate is bound. |
| `--callee-description-input <file>` | A callee description, as `--callee-description-output` writes it, to generate from in place of the library. |
| `--cexport-output-dir <dir>` | Where to write the C export, in the library's language. The directory holds only what crossbind writes, as the table below lists. |
| `--cexport-symbol-prefix <prefix>` | The prefix of the C functions. Defaults to the name of the package or the crate. Not with `--callee-description-input`, as the description has the C names already. |
| `--go-binding-output <file>` | Where to write the binding in Go, in a directory of its own, as it is a package. Not for a library in Go, whose package can be imported. |
| `--go-binding-link-name <name>` | The name of the static library that the binding in Go links, as `--rust-binding-link-name` is for Rust. |
| `--go-binding-package-name <name>` | The name of the package of the binding in Go. Defaults to the name of the crate. |
| `--rust-binding-output <file>` | Where to write the binding in Rust. |
| `--rust-binding-link-name <name>` | The name of the static library, `lib<name>.a`, that the binding in Rust links. Defaults to the name of the C export's directory, so set it if you name the library differently when you build it, or if `--cexport-output-dir` is not given. |
| `--lean-binding-output <file>` | Where to write the binding in Lean, a `.lean` file. Its C glue is written next to it, to the same path with the extension `.c`, unless `--lean-binding-c-output` is given. |
| `--lean-binding-c-output <file>` | Where to write the C glue of the binding in Lean. Defaults to the path of `--lean-binding-output` with its extension `.lean` replaced by `.c`. |
| `--lean-binding-namespace <namespace>` | The namespace of the binding in Lean. Defaults to the name of the package or the crate, capitalized. |
| `--callee-description-output <file>` | Where to write the callee description, as JSON: what crossbind read of the library, which the bindings are generated from. Useful to inspect, or to keep in the repository to review changes of the library's API. |

Exactly one of `--go-callee-package`, `--rust-callee-crate` and `--callee-description-input` is required. Only the outputs that are given are written. With none of `--cexport-output-dir`, `--go-binding-output`, `--rust-binding-output`, `--lean-binding-output` and `--callee-description-output`, crossbind only reads the library, and fails if it cannot, or warns of what it skips, which checks the library without writing anything. Missing directories of the output files are created.

What crossbind writes to `--cexport-output-dir` depends on the library's language:

| Library (callee) | Files | What they are |
|---|---|---|
| Go | `main.go` | A `main` package to be built with `go build -buildmode=c-archive` |
| Rust | `Cargo.toml`, `src/lib.rs` | A crate with `crate-type = ["staticlib"]`, to be built with `cargo build --release` into a library named after the directory |
| Lean 4 (planned) | a `.lean` file and a `.c` file | The `@[export]` definitions, and the C glue that turns them into the C functions |

crossbind writes only these files, and leaves anything else in the directory as it is.

### What is bound

The package's exported functions, the exported methods of its exported struct types, and the exported fields of those types are bound, as long as all their types are supported. The fields are bound as read-only getters. Everything else is skipped with a warning.

| Go | Rust | Lean | Notes |
|---|---|---|---|
| `bool`, integer and floating-point types | `bool`, `i8` … `u64`, `f32`, `f64` | `Bool`, `Int8` … `UInt64`, `Float32`, `Float` | `int`, `uint` and `uintptr` are 64-bit. |
| `string` | `&str` in, `String` out | `String` | Copied each way. Bytes that are not UTF-8 are replaced. |
| `[]byte` | `&[u8]` in, `Vec<u8>` out | `ByteArray` | Copied each way. |
| An exported struct type `T` or `*T` | A handle type `T` | An opaque type `T` | A handle of `T` holds its own copy of the value. A handle of `*T` shares the pointer. Released when the Rust value is dropped, or when Lean frees the object. |
| `func(...)` with supported parameters, other than handles, and no results | `impl FnMut(...)` | `... → IO Unit` | A callback. In Rust, strings and bytes passed to it are borrowed for the call, not copied. Lean copies them. |
| A last result of type `error` | `Result<_, Error>` | An `IO` error | The error message becomes `Error`, or an `IO.userError`. A panic in such a function is recovered and returned as an error. |

A function with several results returns a tuple. In Lean, every function is in `IO`, whether it returns an error or not, since a Go function may have side effects. If a callback throws, the callback is not called again, and the error is thrown when the Go function returns.

Not supported yet: named types other than the struct types, maps, other slices, interfaces, channels, generics, and variadic functions.

### A library in Rust

```sh
rustup toolchain install nightly-2026-12-01 --profile minimal
crossbind \
  --rust-callee-crate ./counter \
  --cexport-output-dir ./cexport/counter \
  --go-binding-output ./counterbinding/counter.go \
  --lean-binding-output ./Counter.lean
cargo build --release --manifest-path ./cexport/counter/Cargo.toml
```

This builds `./cexport/counter/target/release/libcounter.a`. The C export depends on the crate by its path, relative to the directory of the C export.

The public functions at the root of the crate are bound, and its public structs, with their public fields and the public methods of their own `impl` blocks. What is in modules or re-exported with `pub use` is not bound yet.

| Rust | Go | Lean | Notes |
|---|---|---|---|
| `bool`, integer and floating-point types | `bool`, `int8` … `uint64`, `float32`, `float64` | `Bool`, `Int8` … `UInt64`, `Float32`, `Float` | `isize` and `usize` are 64-bit. |
| `&str` or `String` in, `String` out | `string` | `String` | Copied. A Go string that is not UTF-8 is an error. |
| `&[u8]` or `Vec<u8>` in, `Vec<u8>` out | `[]byte` | `ByteArray` | Copied, but for a `&[u8]` from Go, which the call borrows. |
| `&T` or `&mut T` in, `T` out, for a struct `T` | `*T`, to be closed | An opaque type `T` | A handle. |
| `impl Fn`, `FnMut` or `FnOnce`, `&dyn Fn`, `&mut dyn FnMut` | `func(...)` | `... → IO Unit` | A callback, with no results. |
| `Result<T, E>`, with `E: Display` | A last result of type `error` | An `IO` error | The message is the one of `to_string`. |

- A tuple is several results.
- A panic of any function is returned as an error, so every function in Go has a last result of type `error`, other than the getters of the fields. It needs `panic = "unwind"`, the default.
- A value that a call uses already, as when a callback calls back with the same handle, cannot be borrowed again in conflict: the call returns an error. The getter of a field has no error to return, and aborts.
- Not supported yet: methods that take `self`, functions of a type without `self`, results that borrow, generics, traits, enums, `Option` and `async`.

#### Go

The binding is a package, which the program in Go uses as any other. Names become those of Go, as `new_counter` becomes `NewCounter`:

```go
c, err := counter.NewCounter("apples")
if err != nil {
	log.Fatal(err)
}
defer c.Close()
if _, err := c.Add(3); err != nil {
	log.Fatal(err)
}
fmt.Println(c.Total()) // 3
_, err = c.Add(-1)
fmt.Println(err) // negative
err = c.Each(2, func(i int64, name string) { fmt.Printf("%d: %s\n", i, name) })
```

The binding names the library and the system libraries that Rust needs, but not the directory of the library. Give it in another file of the package, `./counterbinding/link.go` here, whose path is relative to it:

```go
package counter

// #cgo LDFLAGS: -L${SRCDIR}/../cexport/counter/target/release
import "C"
```

- A handle is released with `Close`, not by the garbage collector. Using a closed handle panics, and so does closing one in a callback of a call that uses it.
- A handle is to be used by one goroutine at a time. If the value is bound to its thread, which Rust calls not `Send`, the goroutine is to call `runtime.LockOSThread` before it makes the value.
- If a callback panics, it is not called again, and the call panics with the same value once the Rust function returns. A callback must not call `runtime.Goexit`, as `t.FailNow` of `testing` does.
- Where two names become the same in Go, one gets an underscore after it, such as `Total_` for the getter of a field next to a method `total`, or `Close_` for a method `close`.
- `go build` does not notice that the library has changed. After building the C export again, build the program with `go build -a`, or remove the old program first.
- A program can link at most one library built from a C export of Rust, as each carries the standard library of Rust.

### Safety and threads

- In Rust, handle types are neither `Send` nor `Sync`, because nothing tells the tool that the Go value behind them is safe to share. Wrap them yourself if you know that it is.
- A panic in a function that does not return an error is not recovered, and aborts the program, as an unrecovered panic in Go does.
- Only one Go runtime can live in a process. A program can therefore link at most one archive built by `go build -buildmode=c-archive`, and a Go program cannot be the caller of a library in Go. Binding several packages into one C export is not supported yet.

### How it works

Each Go function becomes a C function named `<prefix>_<Function>`, and each method becomes `<prefix>_<Type>_<Method>`. Arguments come first. Results are written through pointers that follow the arguments. A function that can fail returns its error message as a C string, or `NULL` on success.

- **Strings and bytes** cross as a pointer and a length, so a NUL in the middle survives. Results are allocated with `C.malloc` and released by the binding with `<prefix>_free`.
- **Struct values** stay in Go. They cross as `runtime/cgo.Handle`, an integer that the binding releases with `<prefix>_<Type>_free`.
- **Callbacks** cross as a C function pointer plus a pointer to the closure's data. The binding in Rust generates the C function as a trampoline, generic over the closure type. In Lean, the C glue has a trampoline for each callback parameter, which applies the Lean closure. In Go, the binding exports one for each with `//export`, and the pointer is a `runtime/cgo.Handle` of the Go closure.

A library in Rust is exported in the same way, with a value behind a handle in a `Box<RefCell<T>>`, and an error message from every function but the getters.

The binding in Lean declares each function as an `@[extern]` `opaque`, implemented by the C glue. The C glue calls the C export, and converts between Lean objects and C values. A handle is a Lean external object, whose finalizer releases the handle.

The generated code is meant to be kept in your repository, and generated again when the callee changes.

## crosscall

crosscall, a planned sibling of crossbind, is for when the callee runs as a child process instead of being linked in. Like crossbind, it is to be a family of tools and libraries, one for each language: `crosscall-go`, `crosscall-rust`, `crosscall-lean` and so on. It will call the callee's functions over JSON-RPC 2.0 on standard input and output, through clients generated from an OpenRPC schema that the callee describes itself with.

crosscall will also be able to link a callee in, by passing the same messages through a C function instead of a pipe. crossbind is the alternative to that: it binds the callee's API directly, with no messages and no schema.
