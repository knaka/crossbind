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
