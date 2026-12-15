package crossbind

import (
	"bytes"
	"encoding/json"
)

// The callee description: what the binding generators read of a callee, whatever its language. It holds only what crosses the C ABI, and the names that the generators need, and can be written as JSON.

// calleeDescriptionVersion is the version of the format of the callee description, which changes whenever the format changes incompatibly.
const calleeDescriptionVersion = 1

// calleeDescription describes what is bound of a callee.
type calleeDescription struct {
	Version int          `json:"version"`
	Callee  calleeOrigin `json:"callee"`
	// Prefix is put before the name of each C function of the C export.
	Prefix string `json:"prefix"`
	// WindowsMaxStackSize is, on Windows, the largest stack in bytes that a thread may have to call the C export, as the runtime of the callee requires; no limit if 0. A caller whose runtime makes larger stacks of its own makes them smaller.
	WindowsMaxStackSize uint64              `json:"windowsMaxStackSize,omitempty"`
	Handles             []describedHandle   `json:"handles"`
	Funcs               []describedFunction `json:"funcs"`
}

// calleeOrigin tells which callee a description is of.
type calleeOrigin struct {
	// Language is the language of the callee, such as go.
	Language string `json:"language"`
	// Package is the unit of the callee in its language: for Go, the import path of the package.
	Package string `json:"package"`
	// Name is the short name of the callee, from which the names of the bindings are made by default: for Go, the name of the package.
	Name string `json:"name"`
}

// describedHandle is a type of the callee whose values the caller holds as handles.
type describedHandle struct {
	// Name is the name of the type as the callee spells it.
	Name string `json:"name"`
	Doc  string `json:"doc,omitempty"`
	// CName is the prefix of the C functions of the type, <prefix>_<Type>, which <prefix>_<Type>_free releases a handle with.
	CName string `json:"cName"`
	// Fields are bound as getters, read only.
	Fields  []describedField    `json:"fields"`
	Methods []describedFunction `json:"methods"`
}

// describedField is a field of a handle type, bound as a getter.
type describedField struct {
	Name string `json:"name"`
	Doc  string `json:"doc,omitempty"`
	// CName is the C function of the getter, <prefix>_<Type>_<Field>.
	CName string        `json:"cName"`
	Type  describedType `json:"type"`
}

// describedFunction is a function of the callee, or a method of a handle type, which takes the handle before its parameters.
type describedFunction struct {
	Name string `json:"name"`
	Doc  string `json:"doc,omitempty"`
	// CName is the C function that calls it, <prefix>_<Function>, or <prefix>_<Type>_<Method> for a method.
	CName  string           `json:"cName"`
	Params []describedParam `json:"params"`
	// Results are the results other than an error.
	Results []describedType `json:"results"`
	// ReturnsError tells that the function may fail, with an error whose message the C function returns.
	ReturnsError bool `json:"returnsError"`
}

// describedParam is a parameter of a function.
type describedParam struct {
	Name string        `json:"name"`
	Type describedType `json:"type"`
}

// The kinds of a describedType, the ways that a value crosses the C ABI.
const (
	describedScalar   = "scalar"
	describedString   = "string"
	describedBytes    = "bytes"
	describedHandleOf = "handle"
	describedCallback = "callback"
)

// describedType is how a value crosses the C ABI: its kind, and what the kind needs to know.
type describedType struct {
	Kind string `json:"kind"`
	// Scalar is the scalar of the kind scalar, named by its width, as bool, i8 to i64, u8 to u64, f32 and f64, rather than by the type of any language.
	Scalar string `json:"scalar,omitempty"`
	// Handle is the name of the handle type of the kind handle.
	Handle string `json:"handle,omitempty"`
	// Params are the parameters of the kind callback.
	Params []describedType `json:"params,omitempty"`
}

// cScalarTypes are the C types of the scalars, keyed by their names.
var cScalarTypes = map[string]string{
	"bool": "bool",
	"i8":   "int8_t",
	"i16":  "int16_t",
	"i32":  "int32_t",
	"i64":  "int64_t",
	"u8":   "uint8_t",
	"u16":  "uint16_t",
	"u32":  "uint32_t",
	"u64":  "uint64_t",
	"f32":  "float",
	"f64":  "double",
}

// callbackCParams is the C parameters of a callback for a value of the type callbackParamType, named name, as the C ABI contract has them.
func (callbackParamType describedType) callbackCParams(name string) []string {
	switch callbackParamType.Kind {
	case describedString:
		return []string{"const char *" + name, "size_t " + name + "_len"}
	case describedBytes:
		return []string{"const void *" + name, "size_t " + name + "_len"}
	default:
		return []string{cScalarTypes[callbackParamType.Scalar] + " " + name}
	}
}

// describe turns the model pkgAPI of a callee of Go into its callee description.
func describe(pkgAPI *api) *calleeDescription {
	description := &calleeDescription{
		Version:             calleeDescriptionVersion,
		Callee:              calleeOrigin{Language: "go", Package: pkgAPI.pkgPath, Name: pkgAPI.pkgName},
		Prefix:              pkgAPI.prefix,
		WindowsMaxStackSize: pkgAPI.windowsMaxStackSize,
		Handles:             []describedHandle{},
		Funcs:               []describedFunction{},
	}
	for _, handle := range pkgAPI.handles {
		describedHandle := describedHandle{Name: handle.name, Doc: handle.doc, CName: pkgAPI.prefix + "_" + handle.name, Fields: []describedField{}, Methods: []describedFunction{}}
		for _, boundField := range handle.fields {
			describedHandle.Fields = append(describedHandle.Fields, describedField{Name: boundField.name, Doc: boundField.doc, CName: describedHandle.CName + "_" + boundField.name, Type: describeType(boundField.valueType)})
		}
		for _, method := range handle.methods {
			describedHandle.Methods = append(describedHandle.Methods, describeFunction(method, pkgAPI.prefix))
		}
		description.Handles = append(description.Handles, describedHandle)
	}
	for _, boundFunc := range pkgAPI.funcs {
		description.Funcs = append(description.Funcs, describeFunction(boundFunc, pkgAPI.prefix))
	}
	return description
}

// describeFunction describes the function or method boundFunc of the callee whose C functions are prefixed with prefix.
func describeFunction(boundFunc *function, prefix string) describedFunction {
	described := describedFunction{Name: boundFunc.name, Doc: boundFunc.doc, CName: boundFunc.cName(prefix), Params: []describedParam{}, Results: []describedType{}, ReturnsError: boundFunc.returnsError}
	for _, boundParam := range boundFunc.params {
		described.Params = append(described.Params, describedParam{Name: boundParam.name, Type: describeType(boundParam.valueType)})
	}
	for _, resultType := range boundFunc.results {
		described.Results = append(described.Results, describeType(resultType))
	}
	return described
}

// describeType describes how a value of the type boundType crosses the C ABI. The Rust type of a scalar is the name of its width.
func describeType(boundType valueType) describedType {
	switch boundType.kind {
	case kindString:
		return describedType{Kind: describedString}
	case kindBytes:
		return describedType{Kind: describedBytes}
	case kindHandle:
		return describedType{Kind: describedHandleOf, Handle: boundType.handle.name}
	case kindCallback:
		described := describedType{Kind: describedCallback}
		for _, callbackParamType := range boundType.callbackParams {
			described.Params = append(described.Params, describeType(callbackParamType))
		}
		return described
	default:
		return describedType{Kind: describedScalar, Scalar: boundType.scalar.rustType}
	}
}

// marshalCalleeDescription writes description as JSON, indented, with a newline at its end, and with the characters of HTML in the doc comments as they are.
func marshalCalleeDescription(description *calleeDescription) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(description); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
