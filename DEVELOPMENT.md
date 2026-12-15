# Development

How to build, test and change crossbind. How it works and why is in [docs/design.md](docs/design.md), and what is planned in the files `docs/plan-*.md`: now [Lean 4 as a callee](docs/plan-lean-callee.md).

## Setup

[mise](https://mise.jdx.dev/) installs the toolchains that the tests need: Go, Rust, a nightly toolchain of Rust for rustdoc, and elan for Lean. `./mise` in this repository downloads mise itself, so nothing has to be installed first. On Windows, use `.\mise.cmd`.

Run every tool through it, so that its version is the pinned one:

```sh
./mise exec -- go build ./...
./mise exec -- go run ./cmd/crossbind --help
```

## Tests

```sh
./mise exec -- go test ./...
./mise exec -- go test -short ./...
./mise exec -- go vet ./...
```

With `-short`, the tests that build static libraries and callers, or that run `cargo` to read a crate, are skipped.

The end-to-end tests build the C export of a fixture, link a caller with it through a generated binding, and run the caller, which prints `ok` if all its checks pass. Every fixture offers the same API, so that each caller can call each of them.

| Path | What it has |
| --- | --- |
| `testdata/callee/<language>/fixture` | The library that is bound, with something of each kind that is bound, and some that is skipped |
| `testdata/caller/<language>` | The program that calls each function of the fixture |
| `callee_<language>_test.go` | The tests of the extractor, and the end-to-end tests of the callee with each caller |
| `caller_<language>_test.go` | The tests of what is of the caller only, and the helper that builds the caller |
| `description_test.go` | The tests of the callee description, whatever the language |
| `helpers_test.go` | The helpers that they all share |

CI (`.github/workflows/test.yml`) runs the tests on Linux, macOS and Windows on every push. A callee of Rust with a caller of Lean is skipped on Windows: [#1](https://github.com/knaka/crossbind/issues/1).

## Files

The files are named by role, so that each language adds files of its own:

| File | What it has |
| --- | --- |
| `callee_<language>.go` | The extractor, which reads a callee of the language |
| `callee_<language>_cexport.go` | The generator of its C export |
| `caller_<language>.go` | The generator of the binding of a caller of the language |
| `templates/` | The templates of the generated code: `cexport.*` and `binding.*` |
| `description.go` | The callee description, which the extractors make and the generators read |
| `crossbind.go` | `Generate`, which runs them |
| `cmd/crossbind` | The command |

## When you change something

- **The nightly toolchain of rustdoc.** Change these together: `rustdocToolchain` and `rustdocFormatVersion` in `callee_rust.go`, the toolchain in `.mise.toml`, and the requirements and the example in `README.md`. The extractor reads one `format_version` only, so check the types that it reads the JSON into against the new one.
- **The stable toolchain of Rust.** Check that `goSystemLibs` in `caller_go.go` still has what `cargo rustc -- --print native-static-libs` lists for a static library on Linux and Windows.
- **The C ABI contract.** The C exports and the bindings are written in pairs: change every `cexport` and `binding` template that the change concerns, and the contract in `docs/design.md`.
- **The callee description.** Change `calleeDescriptionVersion` if the change is incompatible. Keep what only a C export needs in `cexport`.
- **The options.** They are in three places: `cmd/crossbind/main.go`, with its usage comment, `Options` in `crossbind.go`, and the table in `README.md`.
- **A plan that is implemented.** Move what still holds to `docs/design.md`, with the reasons and what was not taken, and remove the plan.

## Release

Pushing a tag `v*` runs `.github/workflows/release.yml`, which builds the command with GoReleaser (`.goreleaser.yaml`) and publishes it on GitHub. `.mise.release.toml` leaves the toolchains of Rust and Lean out of it, as it needs Go alone.
