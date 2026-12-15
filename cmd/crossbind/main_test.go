package main

import (
	"bytes"
	"testing"
)

// TestCrossbindEntryWithoutArgs checks that crossbindEntry, given no arguments and no flags, fails with the error of the flags that are required, and writes nothing itself, as main prints the error.
func TestCrossbindEntryWithoutArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := crossbindEntry(&crossbindParams{
		exeName: appID,
		stdout:  &stdout,
		stderr:  &stderr,
	})
	if err == nil {
		t.Fatal("no error")
	}
	if want := "exactly one of --go-callee-package, --rust-callee-crate and --callee-description-input is required"; err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}
	if stdout.Len() > 0 || stderr.Len() > 0 {
		t.Errorf("wrote stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

// TestVersionString checks that the version that GoReleaser sets is shown without the leading "v", and that a build without one still shows something.
func TestVersionString(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })
	for _, v := range []string{"0.9.1", "v0.9.1"} {
		version = v
		if got := versionString(); got != "0.9.1" {
			t.Errorf("version %q is shown as %q, want %q", v, got, "0.9.1")
		}
	}
	version = ""
	if versionString() == "" {
		t.Error("no version is shown without the one of GoReleaser")
	}
}
