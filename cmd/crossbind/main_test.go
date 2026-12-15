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
