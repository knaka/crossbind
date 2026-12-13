-- The Lake package that the test of crossbind copies to a directory of its own, with the binding of the fixture of a callee, such as testdata/callee/go/fixture, its C glue, and the static library of its C export, to build testdata/caller/lean/Main.lean against them.

import Lake
open Lake DSL System

package caller

/-- The static library that the C export is built into, as an input, so that the executable is linked again when it changes. -/
input_file libfixture where
  path := "libfixture.a"

/-- The C glue of the binding, compiled with leanc, which finds the headers of Lean and of the C library that comes with it. -/
target fixtureGlue pkg : FilePath := do
  let srcJob ← inputTextFile <| pkg.dir / "Fixture.c"
  buildO (pkg.buildDir / "c" / "Fixture.o") srcJob #[] #["-fPIC"] (← getLeanc)

lean_lib Fixture

@[default_target]
lean_exe caller where
  root := `Main
  moreLinkObjs := #[fixtureGlue, libfixture]
  /- On Windows, leanc links an executable with a stack of 100 MiB, `-Wl,--stack,104857600`, which each thread created without a size of its own also gets, such as the one that starts the Go runtime of the C export. The Go runtime refuses a thread whose stack is larger than 64 MiB with the fatal error "bad g0 stack", in runtime.minit, so the stack is made 64 MiB, as large as the Go runtime takes. leanc puts its own flags after these, and the last `--stack` is the one taken, so the size is passed to the COFF linker of lld with `-Xlink`, which comes after them. The thread that Lean runs main on has a stack of its own, which the C glue makes 32 MiB with LEAN_STACK_SIZE_KB before main. -/
  moreLinkArgs := if Platform.isWindows then #["-Wl,-Xlink=-stack:67108864"] else #[]
