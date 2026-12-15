package crossbind

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// The C export of a callee of Rust, a crate of Rust written with templates/cexport.rs.tmpl and templates/cexport.Cargo.toml.tmpl from a rustCExportFile.

//go:embed templates/cexport.rs.tmpl
var rustCExportTemplateText string

//go:embed templates/cexport.Cargo.toml.tmpl
var rustCExportManifestTemplateText string

var (
	rustCExportTemplate         = newTemplate("cexport.rs.tmpl", rustCExportTemplateText)
	rustCExportManifestTemplate = newTemplate("cexport.Cargo.toml.tmpl", rustCExportManifestTemplateText)
)

// rustCExportFile is what templates/cexport.rs.tmpl and templates/cexport.Cargo.toml.tmpl write.
type rustCExportFile struct {
	// Package is the directory of the Cargo package of the callee, and Crate the name of its crate.
	Package, Crate, Prefix string
	// Lib is the name of the static library that the C export builds.
	Lib string
	// CargoPackage and CalleePath are the name and the path of the Cargo package of the callee, as TOML strings, quoted.
	CargoPackage, CalleePath string
	Funcs                    []rustCExportFunction
	Handles                  []rustCExportHandle
}

// rustCExportHandle is the C functions of a handle type: the one that releases a handle, the getters of the fields, and the methods.
type rustCExportHandle struct {
	Name, CPrefix string
	Fields        []rustCExportField
	Methods       []rustCExportFunction
}

// rustCExportFunction is the C function that calls a function or a method of the callee.
type rustCExportFunction struct {
	CName, Callee, Doc string
	Params             []string
	// Conversions are the statements that turn the C parameters into the arguments, with ? on those that can fail.
	Conversions []string
	// Results is the pattern that the result is bound to, empty if there is none.
	Results string
	Call    string
	// Stores are the statements that store the results through the out parameters.
	Stores []string
}

// rustCExportField is the C function that reads a field of a handle type.
type rustCExportField struct {
	CName, Name, Handle, Doc string
	Outs, Stores             []string
}

// rustLibName is a name of a library crate.
var rustLibName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// generateRustCExport writes the C export of the callee of Rust that description describes, to be put in the directory cexportDir: its Cargo.toml, which names the static library after the directory and the callee by its path from there, and its src/lib.rs. cexportDir is to exist.
func generateRustCExport(description *calleeDescription, cexportDir string) (map[string][]byte, error) {
	if description.CExport == nil || description.CExport.CargoPackage == "" {
		return nil, fmt.Errorf("the callee description has no cexport.cargoPackage, the name of the Cargo package of the callee")
	}
	// Without symlinks, as the .. of a relative path go up the real directories.
	cexportRealDir, err := filepath.EvalSymlinks(cexportDir)
	if err != nil {
		return nil, err
	}
	if cexportRealDir, err = filepath.Abs(cexportRealDir); err != nil {
		return nil, err
	}
	lib := strings.ReplaceAll(filepath.Base(cexportRealDir), "-", "_")
	if !rustLibName.MatchString(lib) {
		return nil, fmt.Errorf("the C export of Rust is named after its directory, and %q cannot name a crate", filepath.Base(cexportRealDir))
	}
	calleeRealDir, err := filepath.EvalSymlinks(filepath.FromSlash(description.Callee.Package))
	if err != nil {
		return nil, err
	}
	if calleeRealDir, err = filepath.Abs(calleeRealDir); err != nil {
		return nil, err
	}
	calleePath, err := filepath.Rel(cexportRealDir, calleeRealDir)
	if err != nil {
		// On another volume of Windows.
		calleePath = calleeRealDir
	}
	file := &rustCExportFile{Package: description.Callee.Package, Crate: description.Callee.Name, Prefix: description.Prefix, Lib: lib, CargoPackage: tomlString(description.CExport.CargoPackage), CalleePath: tomlString(filepath.ToSlash(calleePath))}
	for _, boundFunc := range description.Funcs {
		file.Funcs = append(file.Funcs, rustCExportFunctionOf(boundFunc, nil))
	}
	for _, handle := range description.Handles {
		exportHandle := rustCExportHandle{Name: handle.Name, CPrefix: handle.CName}
		for _, boundField := range handle.Fields {
			exportHandle.Fields = append(exportHandle.Fields, rustCExportField{
				CName:  boundField.CName,
				Name:   rustIdent(boundField.Name),
				Handle: handle.Name,
				Doc:    boundField.Doc,
				Outs:   ffiOutParams(boundField.Type, "out0"),
				// value is a reference to the field, as the template has it.
				Stores: rustStore(boundField.Type, "out0", "value", true),
			})
		}
		for _, method := range handle.Methods {
			exportHandle.Methods = append(exportHandle.Methods, rustCExportFunctionOf(method, &handle))
		}
		file.Handles = append(file.Handles, exportHandle)
	}
	var manifest, libSrc bytes.Buffer
	if err := rustCExportManifestTemplate.Execute(&manifest, file); err != nil {
		return nil, err
	}
	if err := rustCExportTemplate.Execute(&libSrc, file); err != nil {
		return nil, err
	}
	return map[string][]byte{"Cargo.toml": manifest.Bytes(), "src/lib.rs": libSrc.Bytes()}, nil
}

// tomlString is text as a basic string of TOML, whose escapes are those of JSON but for /, which needs none.
func tomlString(text string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	// A string always encodes.
	_ = encoder.Encode(text)
	return strings.TrimSpace(out.String())
}

// rustIdent is the identifier of Rust for name, a name of the callee, as a raw identifier if it is a keyword.
func rustIdent(name string) string {
	if rustKeywords[name] {
		return "r#" + name
	}
	return name
}

// rustBorrow is the statement that borrows the value of a handle of the type handleName in the variable name, as a reference ref, & or &mut, or fails if it is borrowed already.
func rustBorrow(name, handleName, ref string) string {
	if ref == "&mut" {
		return fmt.Sprintf("let mut %s = unsafe { value_of::<callee::%s>(%s) }.try_borrow_mut().map_err(|_| %q.to_owned())?;", name, handleName, name, "the "+handleName+" is in use")
	}
	return fmt.Sprintf("let %s = unsafe { value_of::<callee::%s>(%s) }.try_borrow().map_err(|_| %q.to_owned())?;", name, handleName, name, "the "+handleName+" is in use")
}

// rustScalarConversion is the suffix that converts a value from the type of the scalar of scalarType, i64 and so on, to the type that the callee takes, or back with toCallee false, empty if they are the same.
func rustScalarConversion(scalarType describedType, toCallee bool) string {
	if scalarType.CExport == nil || scalarType.CExport.RustType == "" {
		return ""
	}
	if toCallee {
		return " as " + scalarType.CExport.RustType
	}
	return " as " + scalarType.Scalar
}

// rustRef is how the callee takes a parameter of the type paramType: & or &mut, or empty for a value.
func rustRef(paramType describedType) string {
	if paramType.CExport == nil {
		return ""
	}
	return paramType.CExport.Ref
}

// rustCExportFunctionOf is the C function that calls boundFunc, a method of the handle type receiver unless it is nil.
func rustCExportFunctionOf(boundFunc describedFunction, receiver *describedHandle) rustCExportFunction {
	exportFunc := rustCExportFunction{CName: boundFunc.CName, Doc: boundFunc.Doc, Callee: "callee::" + rustIdent(boundFunc.Name)}
	var args []string
	if receiver != nil {
		exportFunc.Callee = "callee::" + receiver.Name + "::" + rustIdent(boundFunc.Name)
		exportFunc.Params = append(exportFunc.Params, "recv: usize")
		ref := "&"
		if boundFunc.CExport != nil && boundFunc.CExport.ReceiverRef != "" {
			ref = boundFunc.CExport.ReceiverRef
		}
		exportFunc.Conversions = append(exportFunc.Conversions, rustBorrow("recv", receiver.Name, ref))
		args = append(args, rustRefOf(ref, "recv"))
	}
	for _, boundParam := range boundFunc.Params {
		paramType := boundParam.Type
		name := "arg_" + boundParam.Name
		exportFunc.Params = append(exportFunc.Params, ffiParams(paramType, name, callbackFFIType(paramType))...)
		ref := rustRef(paramType)
		switch paramType.Kind {
		case describedString:
			exportFunc.Conversions = append(exportFunc.Conversions, fmt.Sprintf("let %s = unsafe { borrow_str(%s, %s_len, %q) }?;", name, name, name, boundParam.Name))
			if ref == "" {
				name += ".to_owned()"
			}
			args = append(args, name)
		case describedBytes:
			exportFunc.Conversions = append(exportFunc.Conversions, fmt.Sprintf("let %s = unsafe { borrow_bytes(%s, %s_len) };", name, name, name))
			if ref == "" {
				name += ".to_vec()"
			}
			args = append(args, name)
		case describedHandleOf:
			exportFunc.Conversions = append(exportFunc.Conversions, rustBorrow(name, paramType.Handle, ref))
			args = append(args, rustRefOf(ref, name))
		case describedCallback:
			closure := "callback_" + boundParam.Name
			exportFunc.Conversions = append(exportFunc.Conversions, rustCallbackClosure(paramType, closure, name))
			if ref != "" {
				closure = rustRefOf(ref, closure)
			}
			args = append(args, closure)
		default:
			args = append(args, name+rustScalarConversion(paramType, true))
		}
	}
	exportFunc.Call = exportFunc.Callee + "(" + strings.Join(args, ", ") + ")"
	if boundFunc.CExport != nil && boundFunc.CExport.ReturnsResult {
		exportFunc.Call += ".map_err(|err| err.to_string())?"
	}
	var resultVars []string
	for i, resultType := range boundFunc.Results {
		outName := fmt.Sprintf("out%d", i)
		resultVar := fmt.Sprintf("r%d", i)
		exportFunc.Params = append(exportFunc.Params, ffiOutParams(resultType, outName)...)
		resultVars = append(resultVars, resultVar)
		exportFunc.Stores = append(exportFunc.Stores, rustStore(resultType, outName, resultVar, false)...)
	}
	switch len(resultVars) {
	case 0:
	case 1:
		exportFunc.Results = resultVars[0]
	default:
		exportFunc.Results = "(" + strings.Join(resultVars, ", ") + ")"
	}
	return exportFunc
}

// rustRefOf is the reference ref, & or &mut, to the variable name: a Ref or a RefMut, which the call takes as a reference to its value, or a closure.
func rustRefOf(ref, name string) string {
	if ref == "&mut" {
		return "&mut " + name
	}
	return "&" + name
}

// rustCallbackClosure is the statement that declares the closure named closure, which calls the C function in the parameter name, with its data in name_data, for a callback of the type callbackType.
func rustCallbackClosure(callbackType describedType, closure, name string) string {
	var params, args []string
	args = append(args, name+"_data")
	for i, callbackParamType := range callbackType.Params {
		paramName := fmt.Sprintf("x%d", i)
		switch callbackParamType.Kind {
		case describedString:
			params = append(params, paramName+": &str")
			args = append(args, paramName+".as_ptr().cast()", paramName+".len()")
		case describedBytes:
			params = append(params, paramName+": &[u8]")
			args = append(args, paramName+".as_ptr().cast()", paramName+".len()")
		default:
			rustType := callbackParamType.Scalar
			if callbackParamType.CExport != nil && callbackParamType.CExport.RustType != "" {
				rustType = callbackParamType.CExport.RustType
			}
			params = append(params, paramName+": "+rustType)
			args = append(args, paramName+rustScalarConversion(callbackParamType, false))
		}
	}
	return fmt.Sprintf("let mut %s = |%s| unsafe { %s(%s) };", closure, strings.Join(params, ", "), name, strings.Join(args, ", "))
}

// rustStore is the statements that store the result value, of the type resultType, or a reference to it if isRef, through the out parameters name.
func rustStore(resultType describedType, name, value string, isRef bool) []string {
	switch resultType.Kind {
	case describedString:
		return []string{fmt.Sprintf("unsafe { store_bytes(%s.as_bytes(), %s.cast(), %s_len) };", value, name, name)}
	case describedBytes:
		if !isRef {
			value = "&" + value
		}
		return []string{fmt.Sprintf("unsafe { store_bytes(%s, %s, %s_len) };", value, name, name)}
	case describedHandleOf:
		return []string{fmt.Sprintf("unsafe { *%s = new_handle(%s) };", name, value)}
	default:
		if isRef {
			value = "*" + value
		}
		return []string{fmt.Sprintf("unsafe { *%s = %s%s };", name, value, rustScalarConversion(resultType, false))}
	}
}
