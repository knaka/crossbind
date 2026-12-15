package crossbind

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/format"
	"strings"
)

// The C export, in Go, written with templates/cexport.go.tmpl from a cexportFile.

//go:embed templates/cexport.go.tmpl
var cexportTemplateText string

var cexportTemplate = newTemplate("cexport.go.tmpl", cexportTemplateText)

// cexportFile is what templates/cexport.go.tmpl writes.
type cexportFile struct {
	PkgPath, Prefix string
	// Callbacks are declared in the preamble, as Go cannot call a C function pointer by itself.
	Callbacks []cexportCallback
	Funcs     []cexportFunction
	Handles   []cexportHandle
}

// cexportCallback is the C type of a callback, with the C function that calls it.
type cexportCallback struct {
	Type string
	// Params are the C parameters of the callback, and Args the arguments that pass them on.
	Params, Args []string
}

// cexportHandle is the C functions of a handle type: the one that releases a handle, the getters of the fields, and the methods.
type cexportHandle struct {
	Name string
	// CPrefix is the prefix of the C functions of the type.
	CPrefix string
	Fields  []cexportField
	Methods []cexportFunction
}

// cexportFunction is the C function that calls a Go function or method.
type cexportFunction struct {
	CName string
	// Callee is the Go function or method that it calls, for its doc comment.
	Callee, Doc string
	Params      []string
	// Closures are the Go functions that call the callbacks, to be passed for them.
	Closures []cexportClosure
	// Results are the variables that the call assigns, err among them if ReturnsError.
	Results []string
	Call    string
	// ReturnsError tells that the Go function returns an error, whose message the C function returns.
	ReturnsError bool
	// Stores are the statements that store the results through the out parameters.
	Stores []string
}

// cexportClosure is the Go function, passed for a callback, that calls the C function of the callback through the C function CType_call of the preamble.
type cexportClosure struct {
	Name, CType  string
	Params, Args []string
}

// cexportField is the C function that reads a field of a handle type.
type cexportField struct {
	CName, Name, Handle, Doc string
	Outs, Stores             []string
}

// goScalarTypes are the Go types of the scalars, keyed by their names, as the C functions of the C export take them, which cgo declares with its own names.
var goScalarTypes = map[string]string{
	"bool": "bool",
	"i8":   "int8",
	"i16":  "int16",
	"i32":  "int32",
	"i64":  "int64",
	"u8":   "uint8",
	"u16":  "uint16",
	"u32":  "uint32",
	"u64":  "uint64",
	"f32":  "float32",
	"f64":  "float64",
}

// goScalarOf is the Go types of the scalar of scalarType: cexportType, as the C export takes it, and goType, as the callee does, which differs where the description tells, as for int.
func goScalarOf(scalarType describedType) (goType, cexportType string) {
	cexportType = goScalarTypes[scalarType.Scalar]
	if scalarType.CExport != nil && scalarType.CExport.GoType != "" {
		return scalarType.CExport.GoType, cexportType
	}
	return cexportType, cexportType
}

// isPointerHandle tells whether the handle of handleType is of *T rather than of T.
func isPointerHandle(handleType describedType) bool {
	return handleType.CExport != nil && handleType.CExport.Pointer
}

// generateGoCExport writes the C export of the callee of Go that description describes, formatted as gofmt does.
func generateGoCExport(description *calleeDescription) ([]byte, error) {
	file := &cexportFile{PkgPath: description.Callee.Package, Prefix: description.Prefix}
	for _, boundFunc := range description.Funcs {
		file.Funcs = append(file.Funcs, file.function(boundFunc, nil))
	}
	for _, handle := range description.Handles {
		exportHandle := cexportHandle{Name: handle.Name, CPrefix: handle.CName}
		for _, boundField := range handle.Fields {
			exportHandle.Fields = append(exportHandle.Fields, cexportField{
				CName:  boundField.CName,
				Name:   boundField.Name,
				Handle: handle.Name,
				Doc:    boundField.Doc,
				Outs:   goOutParams(boundField.Type, "out0"),
				// v is the variable that the template reads the field into.
				Stores: goStore(boundField.Type, "out0", "v"),
			})
		}
		for _, method := range handle.Methods {
			exportHandle.Methods = append(exportHandle.Methods, file.function(method, &handle))
		}
		file.Handles = append(file.Handles, exportHandle)
	}
	var out bytes.Buffer
	if err := cexportTemplate.Execute(&out, file); err != nil {
		return nil, err
	}
	src, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting the generated Go: %w\n%s", err, out.Bytes())
	}
	return src, nil
}

// goParams is the parameters of a C function for an argument of the type argType, named name. callbackCType is the C type of a callback, declared in the preamble.
func goParams(argType describedType, name, callbackCType string) []string {
	switch argType.Kind {
	case describedString:
		return []string{name + " *C.char", name + "_len C.size_t"}
	case describedBytes:
		return []string{name + " unsafe.Pointer", name + "_len C.size_t"}
	case describedHandleOf:
		return []string{name + " uintptr"}
	case describedCallback:
		return []string{name + " C." + callbackCType, name + "_data unsafe.Pointer"}
	default:
		_, cexportType := goScalarOf(argType)
		return []string{name + " " + cexportType}
	}
}

// goOutParams is the parameters of a C function that take a result of the type resultType, the pointers that it is stored through.
func goOutParams(resultType describedType, name string) []string {
	switch resultType.Kind {
	case describedString:
		return []string{name + " **C.char", name + "_len *C.size_t"}
	case describedBytes:
		return []string{name + " *unsafe.Pointer", name + "_len *C.size_t"}
	case describedHandleOf:
		return []string{name + " *uintptr"}
	default:
		_, cexportType := goScalarOf(resultType)
		return []string{name + " *" + cexportType}
	}
}

// goStore is the statements that store the result value, of the type resultType, through the out parameters name. A string or bytes is copied to memory of C, which the caller releases with <prefix>_free, and a value of a handle type is put in a new handle.
func goStore(resultType describedType, name, value string) []string {
	switch resultType.Kind {
	case describedString:
		return []string{fmt.Sprintf("*%s = (*C.char)(C.CBytes([]byte(%s)))", name, value), fmt.Sprintf("*%s_len = C.size_t(len(%s))", name, value)}
	case describedBytes:
		return []string{fmt.Sprintf("*%s = C.CBytes(%s)", name, value), fmt.Sprintf("*%s_len = C.size_t(len(%s))", name, value)}
	case describedHandleOf:
		if isPointerHandle(resultType) {
			return []string{fmt.Sprintf("*%s = uintptr(cgo.NewHandle(%s))", name, value)}
		}
		// A handle of T holds a pointer to a copy of the value, so that methods of *T can be called on it too.
		return []string{fmt.Sprintf("*%s = uintptr(cgo.NewHandle(&%s))", name, value)}
	default:
		if goType, cexportType := goScalarOf(resultType); cexportType != goType {
			return []string{fmt.Sprintf("*%s = %s(%s)", name, cexportType, value)}
		}
		return []string{fmt.Sprintf("*%s = %s", name, value)}
	}
}

// goHandle is the expression of the value that the handle in the variable handleVar holds, as T or as *T as handleArgType tells.
func goHandle(handleArgType describedType, handleVar string) string {
	value := fmt.Sprintf("cgo.Handle(%s).Value().(*lib.%s)", handleVar, handleArgType.Handle)
	if isPointerHandle(handleArgType) {
		return value
	}
	return "*" + value
}

// callbackCArgs is the arguments of the call of a callback for the Go value in the variable name. A string or bytes is lent to the callback for the call, which cgo allows as its memory holds no Go pointers.
func callbackCArgs(callbackParamType describedType, name string) []string {
	switch callbackParamType.Kind {
	case describedString:
		return []string{"(*C.char)(unsafe.Pointer(unsafe.StringData(" + name + ")))", "C.size_t(len(" + name + "))"}
	case describedBytes:
		return []string{"unsafe.Pointer(unsafe.SliceData(" + name + "))", "C.size_t(len(" + name + "))"}
	default:
		return []string{"C." + cScalarTypes[callbackParamType.Scalar] + "(" + name + ")"}
	}
}

// callback declares the C type callbackCType of a callback of the type callbackType, and returns the Go function that calls the callback that the parameters name and name_data give.
func (file *cexportFile) callback(callbackType describedType, callbackCType, name string) cexportClosure {
	// The C function gets the data of the callback first, which the binding gives to find the closure.
	callbackDecl := cexportCallback{Type: callbackCType, Params: []string{"void *data"}, Args: []string{"data"}}
	closure := cexportClosure{Name: name + "_go", CType: callbackCType, Args: []string{name, name + "_data"}}
	for i, callbackParamType := range callbackType.Params {
		paramName := fmt.Sprintf("x%d", i)
		for _, cParam := range callbackParamType.callbackCParams(paramName) {
			callbackDecl.Params = append(callbackDecl.Params, cParam)
			// The name of the parameter, after its type, such as x0_len in size_t x0_len, or x0 in const char *x0.
			callbackDecl.Args = append(callbackDecl.Args, cParam[strings.LastIndexAny(cParam, " *")+1:])
		}
		goType, _ := goScalarOf(callbackParamType)
		switch callbackParamType.Kind {
		case describedString:
			goType = "string"
		case describedBytes:
			goType = "[]byte"
		}
		closure.Params = append(closure.Params, paramName+" "+goType)
		closure.Args = append(closure.Args, callbackCArgs(callbackParamType, paramName)...)
	}
	file.Callbacks = append(file.Callbacks, callbackDecl)
	return closure
}

// function is the C function that calls boundFunc, a method of the handle type receiver unless it is nil.
func (file *cexportFile) function(boundFunc describedFunction, receiver *describedHandle) cexportFunction {
	exportFunc := cexportFunction{CName: boundFunc.CName, Doc: boundFunc.Doc, ReturnsError: boundFunc.ReturnsError}
	// target is the Go expression of the function that is called.
	target := "lib." + boundFunc.Name
	exportFunc.Callee = target
	if receiver != nil {
		exportFunc.Params = append(exportFunc.Params, "recv uintptr")
		exportFunc.Callee = fmt.Sprintf("(*lib.%s).%s", receiver.Name, boundFunc.Name)
		target = "cgo.Handle(recv).Value()." + exportFunc.Callee
	}
	var args []string
	for _, boundParam := range boundFunc.Params {
		name := "arg_" + boundParam.Name
		callbackCType := exportFunc.CName + "_" + boundParam.Name + "_fn"
		exportFunc.Params = append(exportFunc.Params, goParams(boundParam.Type, name, callbackCType)...)
		// The Go value of the argument, from its C parameters.
		switch boundParam.Type.Kind {
		case describedString:
			args = append(args, fmt.Sprintf("C.GoStringN(%s, C.int(%s_len))", name, name))
		case describedBytes:
			args = append(args, fmt.Sprintf("C.GoBytes(%s, C.int(%s_len))", name, name))
		case describedHandleOf:
			args = append(args, goHandle(boundParam.Type, name))
		case describedCallback:
			closure := file.callback(boundParam.Type, callbackCType, name)
			exportFunc.Closures = append(exportFunc.Closures, closure)
			args = append(args, closure.Name)
		default:
			if goType, cexportType := goScalarOf(boundParam.Type); cexportType != goType {
				args = append(args, fmt.Sprintf("%s(%s)", goType, name))
			} else {
				args = append(args, name)
			}
		}
	}
	for i, resultType := range boundFunc.Results {
		outName := fmt.Sprintf("out%d", i)
		resultVar := fmt.Sprintf("r%d", i)
		exportFunc.Params = append(exportFunc.Params, goOutParams(resultType, outName)...)
		exportFunc.Results = append(exportFunc.Results, resultVar)
		exportFunc.Stores = append(exportFunc.Stores, goStore(resultType, outName, resultVar)...)
	}
	if boundFunc.ReturnsError {
		exportFunc.Results = append(exportFunc.Results, "err")
	}
	exportFunc.Call = fmt.Sprintf("%s(%s)", target, strings.Join(args, ", "))
	return exportFunc
}
