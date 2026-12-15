package crossbind

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// The tests of the callee description, whatever the language of the callee.

// TestCalleeDescriptionSurvivesJSON checks that the callee description of testdata/callee/go/fixture comes back the same from its JSON, and that the bindings generated from what comes back are the same.
func TestCalleeDescriptionSurvivesJSON(t *testing.T) {
	pkgAPI, _ := loadGoFixture(t)
	description := describe(pkgAPI)
	descriptionJSON, err := marshalCalleeDescription(description)
	if err != nil {
		t.Fatal(err)
	}
	var decoded calleeDescription
	if err := json.Unmarshal(descriptionJSON, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&decoded, description) {
		t.Errorf("decoded %+v\nwant    %+v", decoded, *description)
	}
	if !bytes.Equal(generateRustBinding(&decoded, "fixture"), generateRustBinding(description, "fixture")) {
		t.Error("the binding of Rust differs")
	}
	decodedLean, decodedGlue := generateLeanBinding(&decoded, "Fixture")
	lean, glue := generateLeanBinding(description, "Fixture")
	if !bytes.Equal(decodedLean, lean) || !bytes.Equal(decodedGlue, glue) {
		t.Error("the binding of Lean differs")
	}
}
