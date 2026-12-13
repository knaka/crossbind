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

// generateCExport writes the C export of pkgAPI, formatted as gofmt does.
func generateCExport(pkgAPI *api) ([]byte, error) {
	file := &cexportFile{PkgPath: pkgAPI.pkgPath, Prefix: pkgAPI.prefix}
	for _, boundFunc := range pkgAPI.funcs {
		file.Funcs = append(file.Funcs, file.function(boundFunc))
	}
	for _, handle := range pkgAPI.handles {
		exportHandle := cexportHandle{Name: handle.name, CPrefix: pkgAPI.prefix + "_" + handle.name}
		for _, boundField := range handle.fields {
			exportHandle.Fields = append(exportHandle.Fields, cexportField{
				CName:  exportHandle.CPrefix + "_" + boundField.name,
				Name:   boundField.name,
				Handle: handle.name,
				Doc:    boundField.doc,
				Outs:   goOutParams(boundField.valueType, "out0"),
				// v is the variable that the template reads the field into.
				Stores: goStore(boundField.valueType, "out0", "v"),
			})
		}
		for _, method := range handle.methods {
			exportHandle.Methods = append(exportHandle.Methods, file.function(method))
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
func goParams(argType valueType, name, callbackCType string) []string {
	switch argType.kind {
	case kindString:
		return []string{name + " *C.char", name + "_len C.size_t"}
	case kindBytes:
		return []string{name + " unsafe.Pointer", name + "_len C.size_t"}
	case kindHandle:
		return []string{name + " uintptr"}
	case kindCallback:
		return []string{name + " C." + callbackCType, name + "_data unsafe.Pointer"}
	default:
		return []string{name + " " + argType.scalar.cexportType}
	}
}

// goOutParams is the parameters of a C function that take a result of the type resultType, the pointers that it is stored through.
func goOutParams(resultType valueType, name string) []string {
	switch resultType.kind {
	case kindString:
		return []string{name + " **C.char", name + "_len *C.size_t"}
	case kindBytes:
		return []string{name + " *unsafe.Pointer", name + "_len *C.size_t"}
	case kindHandle:
		return []string{name + " *uintptr"}
	default:
		return []string{name + " *" + resultType.scalar.cexportType}
	}
}

// goStore is the statements that store the result value, of the type resultType, through the out parameters name. A string or bytes is copied to memory of C, which the caller releases with <prefix>_free, and a value of a handle type is put in a new handle.
func goStore(resultType valueType, name, value string) []string {
	switch resultType.kind {
	case kindString:
		return []string{fmt.Sprintf("*%s = (*C.char)(C.CBytes([]byte(%s)))", name, value), fmt.Sprintf("*%s_len = C.size_t(len(%s))", name, value)}
	case kindBytes:
		return []string{fmt.Sprintf("*%s = C.CBytes(%s)", name, value), fmt.Sprintf("*%s_len = C.size_t(len(%s))", name, value)}
	case kindHandle:
		if resultType.pointer {
			return []string{fmt.Sprintf("*%s = uintptr(cgo.NewHandle(%s))", name, value)}
		}
		// A handle of T holds a pointer to a copy of the value, so that methods of *T can be called on it too.
		return []string{fmt.Sprintf("*%s = uintptr(cgo.NewHandle(&%s))", name, value)}
	default:
		if resultType.scalar.cexportType != resultType.scalar.goType {
			return []string{fmt.Sprintf("*%s = %s(%s)", name, resultType.scalar.cexportType, value)}
		}
		return []string{fmt.Sprintf("*%s = %s", name, value)}
	}
}

// goHandle is the expression of the value that the handle in the variable handleVar holds, as T or as *T as handleArgType tells.
func goHandle(handleArgType valueType, handleVar string) string {
	value := fmt.Sprintf("cgo.Handle(%s).Value().(*lib.%s)", handleVar, handleArgType.handle.name)
	if handleArgType.pointer {
		return value
	}
	return "*" + value
}

// callbackCParams is the C parameters of a callback for a value of the type callbackParamType, named name.
func callbackCParams(callbackParamType valueType, name string) []string {
	switch callbackParamType.kind {
	case kindString:
		return []string{"const char *" + name, "size_t " + name + "_len"}
	case kindBytes:
		return []string{"const void *" + name, "size_t " + name + "_len"}
	default:
		return []string{callbackParamType.scalar.cType + " " + name}
	}
}

// callbackCArgs is the arguments of the call of a callback for the Go value in the variable name. A string or bytes is lent to the callback for the call, which cgo allows as its memory holds no Go pointers.
func callbackCArgs(callbackParamType valueType, name string) []string {
	switch callbackParamType.kind {
	case kindString:
		return []string{"(*C.char)(unsafe.Pointer(unsafe.StringData(" + name + ")))", "C.size_t(len(" + name + "))"}
	case kindBytes:
		return []string{"unsafe.Pointer(unsafe.SliceData(" + name + "))", "C.size_t(len(" + name + "))"}
	default:
		return []string{"C." + callbackParamType.scalar.cType + "(" + name + ")"}
	}
}

// callback declares the C type callbackCType of a callback of the type callbackType, and returns the Go function that calls the callback that the parameters name and name_data give.
func (file *cexportFile) callback(callbackType valueType, callbackCType, name string) cexportClosure {
	// The C function gets the data of the callback first, which the binding gives to find the closure.
	callbackDecl := cexportCallback{Type: callbackCType, Params: []string{"void *data"}, Args: []string{"data"}}
	closure := cexportClosure{Name: name + "_go", CType: callbackCType, Args: []string{name, name + "_data"}}
	for i, callbackParamType := range callbackType.callbackParams {
		paramName := fmt.Sprintf("x%d", i)
		for _, cParam := range callbackCParams(callbackParamType, paramName) {
			callbackDecl.Params = append(callbackDecl.Params, cParam)
			// The name of the parameter, after its type, such as x0_len in size_t x0_len, or x0 in const char *x0.
			callbackDecl.Args = append(callbackDecl.Args, cParam[strings.LastIndexAny(cParam, " *")+1:])
		}
		goType := callbackParamType.scalar.goType
		switch callbackParamType.kind {
		case kindString:
			goType = "string"
		case kindBytes:
			goType = "[]byte"
		}
		closure.Params = append(closure.Params, paramName+" "+goType)
		closure.Args = append(closure.Args, callbackCArgs(callbackParamType, paramName)...)
	}
	file.Callbacks = append(file.Callbacks, callbackDecl)
	return closure
}

// function is the C function that calls boundFunc.
func (file *cexportFile) function(boundFunc *function) cexportFunction {
	exportFunc := cexportFunction{CName: boundFunc.cName(file.Prefix), Doc: boundFunc.doc, ReturnsError: boundFunc.returnsError}
	// target is the Go expression of the function that is called.
	target := "lib." + boundFunc.name
	exportFunc.Callee = target
	if boundFunc.receiver != nil {
		exportFunc.Params = append(exportFunc.Params, "recv uintptr")
		exportFunc.Callee = fmt.Sprintf("(*lib.%s).%s", boundFunc.receiver.name, boundFunc.name)
		target = "cgo.Handle(recv).Value()." + exportFunc.Callee
	}
	var args []string
	for _, boundParam := range boundFunc.params {
		name := "arg_" + boundParam.name
		callbackCType := exportFunc.CName + "_" + boundParam.name + "_fn"
		exportFunc.Params = append(exportFunc.Params, goParams(boundParam.valueType, name, callbackCType)...)
		// The Go value of the argument, from its C parameters.
		switch boundParam.valueType.kind {
		case kindString:
			args = append(args, fmt.Sprintf("C.GoStringN(%s, C.int(%s_len))", name, name))
		case kindBytes:
			args = append(args, fmt.Sprintf("C.GoBytes(%s, C.int(%s_len))", name, name))
		case kindHandle:
			args = append(args, goHandle(boundParam.valueType, name))
		case kindCallback:
			closure := file.callback(boundParam.valueType, callbackCType, name)
			exportFunc.Closures = append(exportFunc.Closures, closure)
			args = append(args, closure.Name)
		default:
			if boundParam.valueType.scalar.cexportType != boundParam.valueType.scalar.goType {
				args = append(args, fmt.Sprintf("%s(%s)", boundParam.valueType.scalar.goType, name))
			} else {
				args = append(args, name)
			}
		}
	}
	for i, resultType := range boundFunc.results {
		outName := fmt.Sprintf("out%d", i)
		resultVar := fmt.Sprintf("r%d", i)
		exportFunc.Params = append(exportFunc.Params, goOutParams(resultType, outName)...)
		exportFunc.Results = append(exportFunc.Results, resultVar)
		exportFunc.Stores = append(exportFunc.Stores, goStore(resultType, outName, resultVar)...)
	}
	if boundFunc.returnsError {
		exportFunc.Results = append(exportFunc.Results, "err")
	}
	exportFunc.Call = fmt.Sprintf("%s(%s)", target, strings.Join(args, ", "))
	return exportFunc
}
