package crossbind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	// CExport is what only the generator of the C export of the callee's language needs of the callee, if anything.
	CExport *calleeCExport `json:"cexport,omitempty"`
}

// calleeCExport is what only the generator of the C export of the callee's language needs of the callee.
type calleeCExport struct {
	// CargoPackage is, for Rust, the name of the Cargo package of the crate, which the C export depends on, as Callee.Name is the name of the crate.
	CargoPackage string `json:"cargoPackage,omitempty"`
}

// calleeLanguage is how a language of a callee is named in the code that crossbind writes: name, such as Go, and unit, what the language calls a callee, such as package.
type calleeLanguage struct {
	name, unit string
}

// calleeLanguages are the languages of callees, keyed as calleeOrigin.Language has them.
var calleeLanguages = map[string]calleeLanguage{
	"go":   {"Go", "package"},
	"rust": {"Rust", "crate"},
}

// calleeOrigin tells which callee a description is of.
type calleeOrigin struct {
	// Language is the language of the callee, such as go.
	Language string `json:"language"`
	// Package is the unit of the callee in its language: for Go, the import path of the package; for Rust, the directory of the Cargo package, relative to the current directory if it is given so.
	Package string `json:"package"`
	// Name is the short name of the callee, from which the names of the bindings are made by default: for Go, the name of the package; for Rust, the name of the crate.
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
	// CExport is what only the generator of the C export of the callee's language needs of the function, if anything.
	CExport *describedFunctionCExport `json:"cexport,omitempty"`
}

// describedFunctionCExport is what only the generator of the C export of the callee's language needs of a function.
type describedFunctionCExport struct {
	// ReceiverRef is, for Rust, how a method takes its receiver: & for &self, or &mut for &mut self.
	ReceiverRef string `json:"receiverRef,omitempty"`
	// ReturnsResult tells, for Rust, that the function returns a Result, whose error is the error of the function, as a panic is too.
	ReturnsResult bool `json:"returnsResult,omitempty"`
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
	// CExport is what only the generator of the C export of the callee's language needs of the type, if anything.
	CExport *describedTypeCExport `json:"cexport,omitempty"`
}

// describedTypeCExport is what only the generator of the C export of the callee's language needs of a type.
type describedTypeCExport struct {
	// Pointer tells, for Go, that a handle is of *T rather than of T.
	Pointer bool `json:"pointer,omitempty"`
	// GoType is, for Go, the type of a scalar where it is not the one of its width, as int is not int64.
	GoType string `json:"goType,omitempty"`
	// RustType is, for Rust, the type of a scalar where it is not the one of its width, as usize is not u64.
	RustType string `json:"rustType,omitempty"`
	// Ref is, for Rust, how a parameter is taken: & or &mut for a reference, as &str, &[u8], &T or &mut T, and &dyn Fn or &mut dyn FnMut for a callback, or none for a value, as String, Vec<u8> or impl FnMut.
	Ref string `json:"ref,omitempty"`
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

// describeType describes how a value of the type boundType crosses the C ABI.
func describeType(boundType valueType) describedType {
	switch boundType.kind {
	case kindString:
		return describedType{Kind: describedString}
	case kindBytes:
		return describedType{Kind: describedBytes}
	case kindHandle:
		described := describedType{Kind: describedHandleOf, Handle: boundType.handle.name}
		if boundType.pointer {
			described.CExport = &describedTypeCExport{Pointer: true}
		}
		return described
	case kindCallback:
		described := describedType{Kind: describedCallback}
		for _, callbackParamType := range boundType.callbackParams {
			described.Params = append(described.Params, describeType(callbackParamType))
		}
		return described
	default:
		described := describedType{Kind: describedScalar, Scalar: boundType.scalar.name}
		if boundType.scalar.goType != goScalarTypes[boundType.scalar.name] {
			described.CExport = &describedTypeCExport{GoType: boundType.scalar.goType}
		}
		return described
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

// readCalleeDescription reads the callee description in the file at path, as marshalCalleeDescription writes it, refusing one of another version, with fields that it does not know, or that the generators could not write code of.
func readCalleeDescription(path string) (*calleeDescription, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	description, err := unmarshalCalleeDescription(data)
	if err != nil {
		return nil, fmt.Errorf("reading the callee description %s: %w", path, err)
	}
	return description, nil
}

// unmarshalCalleeDescription reads a callee description from its JSON, as readCalleeDescription does.
func unmarshalCalleeDescription(data []byte) (*calleeDescription, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	// A field that is not known is refused rather than ignored, as it may be one that a newer version added, or a mistake of an edit.
	decoder.DisallowUnknownFields()
	var description calleeDescription
	if err := decoder.Decode(&description); err != nil {
		return nil, err
	}
	if description.Version != calleeDescriptionVersion {
		return nil, fmt.Errorf("version %d is not supported, only %d", description.Version, calleeDescriptionVersion)
	}
	if err := description.validate(); err != nil {
		return nil, err
	}
	return &description, nil
}

// validate checks that the generators can write code of description: that it names the callee and its C functions, and that its types are of the kinds and the scalars that they know, refer to handle types that it has, and have callbacks only where they can be.
func (description *calleeDescription) validate() error {
	if description.Callee.Language == "" || description.Callee.Name == "" || description.Prefix == "" {
		return errors.New("the language and the name of the callee and the prefix are required")
	}
	handles := map[string]bool{}
	for _, handle := range description.Handles {
		if handle.Name == "" || handle.CName == "" {
			return errors.New("a handle type without a name or a C name")
		}
		if handles[handle.Name] {
			return fmt.Errorf("handle type %s: given twice", handle.Name)
		}
		handles[handle.Name] = true
	}
	for _, boundFunc := range description.Funcs {
		if err := boundFunc.validate(handles); err != nil {
			return fmt.Errorf("func %s: %w", boundFunc.Name, err)
		}
	}
	for _, handle := range description.Handles {
		for _, boundField := range handle.Fields {
			if boundField.Name == "" || boundField.CName == "" {
				return fmt.Errorf("handle type %s: a field without a name or a C name", handle.Name)
			}
			if err := boundField.Type.validate(handles, false); err != nil {
				return fmt.Errorf("field %s.%s: %w", handle.Name, boundField.Name, err)
			}
		}
		for _, method := range handle.Methods {
			if err := method.validate(handles); err != nil {
				return fmt.Errorf("method %s.%s: %w", handle.Name, method.Name, err)
			}
		}
	}
	return nil
}

// validate checks a function, whose handle types are to be among handles.
func (boundFunc describedFunction) validate(handles map[string]bool) error {
	if boundFunc.Name == "" || boundFunc.CName == "" {
		return errors.New("no name or no C name")
	}
	for i, boundParam := range boundFunc.Params {
		if boundParam.Name == "" {
			return fmt.Errorf("parameter %d: no name", i)
		}
		// A parameter may be a callback.
		if err := boundParam.Type.validate(handles, true); err != nil {
			return fmt.Errorf("parameter %s: %w", boundParam.Name, err)
		}
	}
	for i, resultType := range boundFunc.Results {
		if err := resultType.validate(handles, false); err != nil {
			return fmt.Errorf("result %d: %w", i, err)
		}
	}
	return nil
}

// validate checks a type, whose handle type is to be among handles. callbackOK tells whether it may be a callback, which only a parameter may be.
func (boundType describedType) validate(handles map[string]bool, callbackOK bool) error {
	switch boundType.Kind {
	case describedScalar:
		if _, ok := cScalarTypes[boundType.Scalar]; !ok {
			return fmt.Errorf("unknown scalar %q", boundType.Scalar)
		}
	case describedString, describedBytes:
	case describedHandleOf:
		if !handles[boundType.Handle] {
			return fmt.Errorf("unknown handle type %q", boundType.Handle)
		}
	case describedCallback:
		if !callbackOK {
			return errors.New("a callback is only a parameter")
		}
		for i, callbackParamType := range boundType.Params {
			// A callback takes neither a callback nor a handle.
			if callbackParamType.Kind == describedHandleOf {
				return fmt.Errorf("callback parameter %d: a handle is not passed to a callback", i)
			}
			if err := callbackParamType.validate(handles, false); err != nil {
				return fmt.Errorf("callback parameter %d: %w", i, err)
			}
		}
	default:
		return fmt.Errorf("unknown kind %q", boundType.Kind)
	}
	return nil
}
