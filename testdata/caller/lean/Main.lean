-- The caller that the test of crossbind links with the C export of the fixture of a callee, such as testdata/callee/go/fixture, to call each of its functions through the binding of Lean, as testdata/caller/rust/main.rs does through that of Rust.

import Fixture

open Fixture

/-- Throw unless actual is expected, naming what is checked. -/
def check [BEq α] [Repr α] (what : String) (actual expected : α) : IO Unit :=
  unless actual == expected do
    throw <| IO.userError s!"{what}: {repr actual}, want {repr expected}"

/-- The message of the error that action throws, or none if it does not throw. -/
def errorOf (action : IO α) : IO (Option String) := do
  try
    discard action
    return none
  catch err =>
    return some (toString err)

def main : IO Unit := do
  let c ← newCounter "abc" 2
  check "name" (← c.name) "abc"
  check "total" (← c.total) 2
  check "ratio" (← c.ratio) 0.5
  check "raw" (← c.raw).toList "abc".toUTF8.toList
  check "flag" (← c.flag) true
  check "add" (← c.add 3) 5
  check "add -1" (← errorOf (c.add (-1))) (some "negative")
  check "describe" (← c.describe) ("abc=5", 1)

  let seen ← IO.mkRef #[]
  c.each 2 fun i label data even => seen.modify (·.push (i, label, data.toList, even))
  check "each" (← seen.get) #[(0, "abc", "abc".toUTF8.toList, true), (1, "abc", "abc".toUTF8.toList, false)]
  -- An error that a callback throws is thrown when the call returns, and the callback is not called again.
  let calls ← IO.mkRef 0
  check "each throwing" (← errorOf (c.each 3 fun _ _ _ _ => do
    calls.modify (· + 1)
    throw <| IO.userError "stop")) (some "stop")
  check "calls" (← calls.get) 1

  let copy ← c.copy
  check "add 1" (← c.add 1) 6
  check "copy total" (← copy.total) 5
  let merged ← merge c copy
  check "merged name" (← merged.name) "abc+abc"
  check "merged total" (← merged.total) 11

  check "reverse" (← reverse "abc".toUTF8).toList "cba".toUTF8.toList
  check "reverse empty" (← reverse ByteArray.empty).size 0
  -- A NUL goes through, as strings go with their lengths.
  check "upper" (← upper "héllo\x00x") "HÉLLO\x00X"
  check "upper empty" (← upper "") ""
  -- Bytes that are not UTF-8 are replaced.
  check "invalid" (← invalid) "a\ufffdb"
  check "panics" (← errorOf panics) (some "panic: boom")
  IO.println "ok"
