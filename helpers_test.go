package crossbind

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The helpers that the tests of every callee and every caller share.
//
// An end-to-end test of a callee builds the C export of its fixture into the static library libfixture.a in a directory of its own, out, and then builds and runs each caller against it with the helpers of the caller, such as buildRustCaller and buildLeanCaller. The fixtures are in testdata/callee/<language>/fixture, and the callers in testdata/caller/<language>; every fixture is to offer the API that the callers call.

// lookTool returns the path of the command name, and fails the test if it is not on PATH, as the toolchains of the callers are to be installed, by mise. It skips the test if the tests are short, as the end-to-end tests that need it build static libraries and callers.
func lookTool(t *testing.T, name string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a static library and a caller")
	}
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatalf("no %s: %v", name, err)
	}
	return path
}

// writeTestFile writes data to the file at path, or fails the test.
func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// copyTestdata copies the file name in the directory dir of testdata, a path with slashes, to the directory out.
func copyTestdata(t *testing.T, dir, name, out string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(dir), name))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(out, name), data)
}

// runCommand runs the command name with args in the directory dir, the current one if empty, and fails the test with its output if it fails.
func runCommand(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	command := exec.Command(name, args...)
	command.Dir = dir
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(command.Args, " "), err, output)
	}
}

// callerTimeout is how long a caller may run, so that one that hangs fails its test rather than all the tests at the timeout of go test.
const callerTimeout = time.Minute

// checkCaller runs the caller callerBin, which prints ok if all its checks pass, and kills it if it runs longer than callerTimeout.
func checkCaller(t *testing.T, callerBin string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), callerTimeout)
	defer (func() { cancel() })()
	command := exec.CommandContext(ctx, callerBin)
	// Stop waiting for the output when the caller is killed, even if a process that it started still holds the pipe.
	command.WaitDelay = 5 * time.Second
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("%s did not finish in %v\n%s", callerBin, callerTimeout, output)
	}
	if err != nil || strings.TrimSpace(string(output)) != "ok" {
		t.Fatalf("%v\n%s", err, output)
	}
}

// exeSuffix is the extension of the executables of the platform.
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
