package crossbind

import (
	"path/filepath"
	"runtime"
	"testing"
)

// The tests of a caller of Rust: how names become Rust names, and the caller testdata/caller/rust/main.rs, built against the C export of each callee.

// TestRustName checks how Go names become Rust names: snake_case, with acronyms kept as words, and keywords made raw or, where they cannot be, suffixed.
func TestRustName(t *testing.T) {
	for name, want := range map[string]string{
		"New":         "new",
		"Walk":        "walk",
		"NewCounter":  "new_counter",
		"HTTPServer":  "http_server",
		"ID":          "id",
		"Type":        "r#type",
		"Self":        "self_",
		"arg0":        "arg0",
		"new_counter": "new_counter",
	} {
		if got := rustName(name); got != want {
			t.Errorf("rustName(%q) = %q, want %q", name, got, want)
		}
	}
}

// buildRustCaller writes the binding of Rust of the callee that description describes to the directory out, where the C export of the fixture is built into libfixture.a, and builds with rustc there testdata/caller/rust/main.rs, a caller that calls each function of the fixture through the binding, returning the path of the caller.
func buildRustCaller(t *testing.T, rustc, out string, description *calleeDescription) string {
	t.Helper()
	writeTestFile(t, filepath.Join(out, "fixture_gen.rs"), generateRustBinding(description, "fixture"))
	copyTestdata(t, "caller/rust", "main.rs", out)
	callerBin := filepath.Join(out, "main"+exeSuffix())
	args := []string{"--edition", "2021", "-L", "native=" + out, "-o", callerBin}
	if runtime.GOOS == "windows" {
		// The C export is built by cgo with MinGW gcc, and registers the initializer of the Go runtime in .ctors, which only the MinGW CRT runs: linked by the MSVC linker, the caller hangs at its first call into Go, waiting for the runtime to start.
		args = append(args, "--target", "x86_64-pc-windows-gnu")
	}
	runCommand(t, "", rustc, append(args, filepath.Join(out, "main.rs"))...)
	return callerBin
}
