package crossbind

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/format"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"unicode"
)

// The binding, in Go, written with templates/binding.go.tmpl from a goBindingFile. It calls the C export through cgo, so a callee of Go has none: its two Go runtimes would clash, and a caller of Go imports it directly.

//go:embed templates/binding.go.tmpl
var goBindingTemplateText string

var goBindingTemplate = newTemplate("binding.go.tmpl", goBindingTemplateText)

// goBindingFile is what templates/binding.go.tmpl writes.
type goBindingFile struct {
	// Package is the unit of the callee, such as the directory of the Cargo package, and Callee its name.
	Package, Callee, Prefix, Link string
	// Language is the name of the language of the callee, such as Rust, and Unit what the language calls a callee, such as crate.
	Language, Unit string
	// PackageName is the name of the Go package of the binding.
	PackageName string
	// LDFlags are the #cgo directives that name the libraries to link, without #cgo.
	LDFlags []string
	// Prototypes are the declarations of the C functions of the C export, other than <prefix>_free.
	Prototypes  []string
	Trampolines []goBindingTrampoline
	Funcs       []goBindingFunction
	Handles     []goBindingHandle

	// handleNames are the Go names of the handle types, keyed by the names of the callee.
	handleNames map[string]string
}

// goBindingHandle is the Go type of a handle type.
type goBindingHandle struct {
	// Name is the name of the Go type, and CalleeName the one of the callee.
	Name, CalleeName, Doc string
	// CPrefix is the prefix of the C functions of the type.
	CPrefix string
	// Methods are the getters of the fields, then the methods.
	Methods []goBindingFunction
}

// goBindingFunction is the Go function that calls a C function of the C export: for a function of the callee, a method, or the getter of a field.
type goBindingFunction struct {
	Doc, Name string
	// Receiver is the Go type of the receiver, empty for a function.
	Receiver        string
	Params, Results []string
	// Statements are the body.
	Statements []string
}

// goBindingTrampoline is the function that Go exports to C, that the callee calls for a callback, and that calls the closure that its data is the handle of.
type goBindingTrampoline struct {
	CName string
	// CParams are the parameters as C declares them, and Params as Go does.
	CParams, Params []string
	// FuncType is the type of the closure.
	FuncType string
	Args     []string
}

// goSystemLibs are the directives that name the system libraries that the standard library of the language of the callee needs, keyed as calleeOrigin.Language: for Rust, what `rustc --print native-static-libs` lists for a static library, other than those that the linker of C links anyway, such as all of macOS.
var goSystemLibs = map[string][]string{
	"rust": {
		"linux LDFLAGS: -lgcc_s -lutil -lrt -lpthread -lm -ldl",
		"windows LDFLAGS: -lkernel32 -lntdll -luserenv -lws2_32 -ldbghelp -lsynchronization",
	},
}

// goName turns a name of the callee, such as "new_counter" of Rust, into an exported Go one, "NewCounter": the words between underscores start in upper case, and the underscores are dropped. A name that cannot start in upper case gets an X before it.
func goName(name string) string {
	var pascal strings.Builder
	for _, word := range strings.Split(name, "_") {
		pascal.WriteString(capitalize(word))
	}
	goName := pascal.String()
	if !token.IsExported(goName) {
		goName = "X" + goName
	}
	return goName
}

// goParamName turns the name of a parameter, such as "max_len" of Rust, into a lowerCamelCase Go one, "maxLen", as goName does into an exported one. It may be a keyword.
func goParamName(name string) string {
	first, rest, _ := strings.Cut(strings.TrimLeft(name, "_"), "_")
	paramName := lowerFirstWord(first)
	for _, word := range strings.Split(rest, "_") {
		paramName += capitalize(word)
	}
	// A name that starts with a digit once its underscores are dropped, or that had nothing else.
	if !token.IsIdentifier(paramName) && !token.IsKeyword(paramName) {
		paramName = "x" + paramName
	}
	return paramName
}

// goLocalName is the names of the variables that the binding declares in its functions, other than those of goReservedNames.
var goLocalName = regexp.MustCompile(`^(out|value|callback|data)[0-9]+(Len)?$`)

// goReservedNames are the names, other than keywords and what Go declares itself, that a function of the binding uses, and that its parameters are not to hide.
var goReservedNames = map[string]bool{
	"cgo": true, "unsafe": true, "recv": true, "err": true, "callback": true, "handle": true, "takeString": true, "takeBytes": true, "takeError": true,
}

// goParamNames turns the names of the parameters params into lowerCamelCase Go ones, each with an underscore after it if it is a keyword, a name that the function uses, or the name of a parameter before it.
func (file *goBindingFile) goParamNames(params []describedParam) []string {
	used := map[string]bool{}
	for _, name := range file.handleNames {
		used["new"+name] = true
	}
	var names []string
	for _, boundParam := range params {
		name := goParamName(boundParam.Name)
		for token.IsKeyword(name) || types.Universe.Lookup(name) != nil || goReservedNames[name] || goLocalName.MatchString(name) || used[name] {
			name += "_"
		}
		used[name] = true
		names = append(names, name)
	}
	return names
}

// lowerFirstWord puts the first word of name in lower case, as NewCounter becomes newCounter: all of the upper-case letters that start it if the name is upper case, as ID, or all but the one that starts the next word, as the S of HTTPServer.
func lowerFirstWord(name string) string {
	runes := []rune(name)
	upper := 0
	for upper < len(runes) && unicode.IsUpper(runes[upper]) {
		upper++
	}
	if upper > 1 && upper < len(runes) && unicode.IsLower(runes[upper]) {
		upper--
	}
	for i := range upper {
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

// uniqueGoName returns name, with underscores after it as long as it is in used, and puts what it returns there.
func uniqueGoName(name string, used map[string]bool) string {
	for used[name] {
		name += "_"
	}
	used[name] = true
	return name
}

// goType is the Go type of a value of the type boundType.
func (file *goBindingFile) goType(boundType describedType) string {
	switch boundType.Kind {
	case describedString:
		return "string"
	case describedBytes:
		return "[]byte"
	case describedHandleOf:
		return "*" + file.handleNames[boundType.Handle]
	case describedCallback:
		var paramTypes []string
		for _, callbackParamType := range boundType.Params {
			paramTypes = append(paramTypes, file.goType(callbackParamType))
		}
		return "func(" + strings.Join(paramTypes, ", ") + ")"
	default:
		return goScalarTypes[boundType.Scalar]
	}
}

// cgoParams is the parameters of the prototype for an argument of the type argType, named name, as cgo calls it: those of the C ABI contract, but for the types that the template tells of.
func cgoParams(argType describedType, name string) []string {
	switch argType.Kind {
	case describedString, describedBytes:
		return []string{"const char *" + name, "size_t " + name + "_len"}
	case describedHandleOf:
		return []string{"uintptr_t " + name}
	case describedCallback:
		return []string{"void (*" + name + ")(" + strings.Join(cgoCallbackParams(argType), ", ") + ")", "uintptr_t " + name + "_data"}
	default:
		return []string{cScalarTypes[argType.Scalar] + " " + name}
	}
}

// cgoOutParams is the parameters of the prototype that take a result of the type resultType, as cgoParams has them.
func cgoOutParams(resultType describedType, name string) []string {
	switch resultType.Kind {
	case describedString, describedBytes:
		return []string{"char **" + name, "size_t *" + name + "_len"}
	case describedHandleOf:
		return []string{"uintptr_t *" + name}
	default:
		return []string{cScalarTypes[resultType.Scalar] + " *" + name}
	}
}

// cgoCallbackParams is the parameters of the C function for a callback of the type callbackType, as the function that Go exports takes them.
func cgoCallbackParams(callbackType describedType) []string {
	params := []string{"uintptr_t data"}
	for i, callbackParamType := range callbackType.Params {
		name := fmt.Sprintf("x%d", i)
		switch callbackParamType.Kind {
		case describedString, describedBytes:
			params = append(params, "uintptr_t "+name, "size_t "+name+"_len")
		default:
			params = append(params, cScalarTypes[callbackParamType.Scalar]+" "+name)
		}
	}
	return params
}

// generateGoBinding writes the binding in Go of the callee that description describes, the package packageName, which links in the static library lib<link>.a. The callee is not to be of Go.
func generateGoBinding(description *calleeDescription, packageName, link string) ([]byte, error) {
	language := calleeLanguages[description.Callee.Language]
	file := &goBindingFile{
		Package: description.Callee.Package, Callee: description.Callee.Name, Prefix: description.Prefix, Link: link,
		Language: language.name, Unit: language.unit, PackageName: packageName,
		LDFlags:     append([]string{"LDFLAGS: -l" + link}, goSystemLibs[description.Callee.Language]...),
		handleNames: map[string]string{},
	}
	// The types are named first, as their names are in those of the functions.
	used := map[string]bool{}
	for _, handle := range description.Handles {
		file.handleNames[handle.Name] = uniqueGoName(goName(handle.Name), used)
	}
	for _, boundFunc := range description.Funcs {
		file.Funcs = append(file.Funcs, file.function(boundFunc, uniqueGoName(goName(boundFunc.Name), used), ""))
	}
	for _, handle := range description.Handles {
		goHandle := goBindingHandle{Name: file.handleNames[handle.Name], CalleeName: handle.Name, Doc: handle.Doc, CPrefix: handle.CName}
		file.Prototypes = append(file.Prototypes, fmt.Sprintf("extern void %s_free(uintptr_t recv);", handle.CName))
		// The methods are named first, so that a getter gives way to a method of its name.
		usedMethods := map[string]bool{"Close": true}
		var methods []goBindingFunction
		for _, method := range handle.Methods {
			methods = append(methods, file.function(method, uniqueGoName(goName(method.Name), usedMethods), goHandle.Name))
		}
		for _, boundField := range handle.Fields {
			goHandle.Methods = append(goHandle.Methods, file.field(boundField, uniqueGoName(goName(boundField.Name), usedMethods), goHandle.Name))
		}
		goHandle.Methods = append(goHandle.Methods, methods...)
		file.Handles = append(file.Handles, goHandle)
	}
	var out bytes.Buffer
	if err := goBindingTemplate.Execute(&out, file); err != nil {
		return nil, err
	}
	src, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting the generated Go: %w\n%s", err, out.Bytes())
	}
	return src, nil
}

// function is the Go function name that calls the C function of boundFunc, a method of the Go type receiver unless it is empty. It declares the C function, and the trampolines of the callbacks, in file.
func (file *goBindingFile) function(boundFunc describedFunction, name, receiver string) goBindingFunction {
	goFunc := goBindingFunction{Doc: boundFunc.Doc, Name: name, Receiver: receiver}
	if goFunc.Doc == "" {
		goFunc.Doc = name + " calls " + boundFunc.Name + "."
	}
	var cParams, args []string
	// handles are the variables of the handles that the call uses, and callbacks those of its callbacks.
	var handles, callbacks []string
	if receiver != "" {
		cParams = append(cParams, "uintptr_t recv")
		args = append(args, "recv.handle.use()")
		handles = append(handles, "recv")
	}
	paramNames := file.goParamNames(boundFunc.Params)
	for i, boundParam := range boundFunc.Params {
		paramName := paramNames[i]
		paramType := boundParam.Type
		goFunc.Params = append(goFunc.Params, paramName+" "+file.goType(paramType))
		cParams = append(cParams, cgoParams(paramType, "arg_"+boundParam.Name)...)
		switch paramType.Kind {
		case describedString:
			args = append(args, fmt.Sprintf("(*C.char)(unsafe.Pointer(unsafe.StringData(%s)))", paramName), fmt.Sprintf("C.size_t(len(%s))", paramName))
		case describedBytes:
			args = append(args, fmt.Sprintf("(*C.char)(unsafe.Pointer(unsafe.SliceData(%s)))", paramName), fmt.Sprintf("C.size_t(len(%s))", paramName))
		case describedHandleOf:
			args = append(args, paramName+".handle.use()")
			handles = append(handles, paramName)
		case describedCallback:
			goTrampoline := file.trampoline(paramType, boundFunc.CName+"_go_"+boundParam.Name)
			file.Trampolines = append(file.Trampolines, goTrampoline)
			callbackVar, dataVar := fmt.Sprintf("callback%d", i), fmt.Sprintf("data%d", i)
			goFunc.Statements = append(goFunc.Statements,
				fmt.Sprintf("%s := &callback[%s]{f: %s}", callbackVar, goTrampoline.FuncType, paramName),
				fmt.Sprintf("%s := cgo.NewHandle(%s)", dataVar, callbackVar),
				fmt.Sprintf("defer (func() { %s.Delete() })()", dataVar))
			args = append(args, "(*[0]byte)(C."+goTrampoline.CName+")", "C.uintptr_t("+dataVar+")")
			callbacks = append(callbacks, callbackVar)
		default:
			args = append(args, "C."+cScalarTypes[paramType.Scalar]+"("+paramName+")")
		}
	}
	// Only a callback can close a handle during the call.
	if len(callbacks) > 0 {
		for _, handleVar := range handles {
			goFunc.Statements = append(goFunc.Statements,
				handleVar+".handle.calls++",
				fmt.Sprintf("defer (func() { %s.handle.calls-- })()", handleVar))
		}
	}
	// values are what the function returns, and takes the statements that make them, and closes those that close the handles among them.
	var values, takes, closes []string
	for i, resultType := range boundFunc.Results {
		outName, valueName := fmt.Sprintf("out%d", i), fmt.Sprintf("value%d", i)
		goFunc.Results = append(goFunc.Results, file.goType(resultType))
		cParams = append(cParams, cgoOutParams(resultType, outName)...)
		declarations, outArgs, value := file.goOut(resultType, outName)
		goFunc.Statements = append(goFunc.Statements, declarations...)
		args = append(args, outArgs...)
		takes = append(takes, valueName+" := "+value)
		values = append(values, valueName)
		if resultType.Kind == describedHandleOf {
			closes = append(closes, valueName+".Close()")
		}
	}
	call := fmt.Sprintf("C.%s(%s)", boundFunc.CName, strings.Join(args, ", "))
	cResult := "void "
	if boundFunc.ReturnsError {
		cResult = "char *"
		call = "err := takeError(" + call + ")"
		goFunc.Results = append(goFunc.Results, "error")
		values = append(values, "err")
	}
	file.prototype(cResult, boundFunc.CName, cParams)
	goFunc.Statements = append(append(goFunc.Statements, call), takes...)
	for _, callbackVar := range callbacks {
		goFunc.Statements = append(goFunc.Statements, "if "+callbackVar+".panicked {")
		goFunc.Statements = append(goFunc.Statements, closes...)
		goFunc.Statements = append(goFunc.Statements, "panic("+callbackVar+".value)", "}")
	}
	if len(values) > 0 {
		goFunc.Statements = append(goFunc.Statements, "return "+strings.Join(values, ", "))
	}
	return goFunc
}

// prototype declares the C function cName, whose result is of the type cResult, with the space or the asterisk before the name.
func (file *goBindingFile) prototype(cResult, cName string, cParams []string) {
	if len(cParams) == 0 {
		cParams = []string{"void"}
	}
	file.Prototypes = append(file.Prototypes, fmt.Sprintf("extern %s%s(%s);", cResult, cName, strings.Join(cParams, ", ")))
}

// goOut is how the binding takes a result of the type resultType from the C function through the out parameters name: the statements that declare the variables, the arguments that point to them, and the expression of the result.
func (file *goBindingFile) goOut(resultType describedType, name string) (declarations, args []string, value string) {
	declarations, args = []string{"var " + name + " *C.char", "var " + name + "Len C.size_t"}, []string{"&" + name, "&" + name + "Len"}
	switch resultType.Kind {
	case describedString:
		return declarations, args, fmt.Sprintf("takeString(%s, %sLen)", name, name)
	case describedBytes:
		return declarations, args, fmt.Sprintf("takeBytes(%s, %sLen)", name, name)
	case describedHandleOf:
		return []string{"var " + name + " C.uintptr_t"}, []string{"&" + name}, fmt.Sprintf("new%s(%s)", file.handleNames[resultType.Handle], name)
	default:
		return []string{"var " + name + " C." + cScalarTypes[resultType.Scalar]}, []string{"&" + name}, goScalarTypes[resultType.Scalar] + "(" + name + ")"
	}
}

// trampoline is the function, named cName, that the callee calls for a callback of the type callbackType.
func (file *goBindingFile) trampoline(callbackType describedType, cName string) goBindingTrampoline {
	goTrampoline := goBindingTrampoline{CName: cName, CParams: cgoCallbackParams(callbackType), Params: []string{"data C.uintptr_t"}, FuncType: file.goType(callbackType)}
	for i, callbackParamType := range callbackType.Params {
		name := fmt.Sprintf("x%d", i)
		switch callbackParamType.Kind {
		case describedString:
			goTrampoline.Params = append(goTrampoline.Params, name+" C.uintptr_t", name+"Len C.size_t")
			goTrampoline.Args = append(goTrampoline.Args, fmt.Sprintf("lentString(%s, %sLen)", name, name))
		case describedBytes:
			goTrampoline.Params = append(goTrampoline.Params, name+" C.uintptr_t", name+"Len C.size_t")
			goTrampoline.Args = append(goTrampoline.Args, fmt.Sprintf("lentBytes(%s, %sLen)", name, name))
		default:
			goTrampoline.Params = append(goTrampoline.Params, name+" C."+cScalarTypes[callbackParamType.Scalar])
			goTrampoline.Args = append(goTrampoline.Args, goScalarTypes[callbackParamType.Scalar]+"("+name+")")
		}
	}
	return goTrampoline
}

// field is the getter name of the field boundField of a handle type whose Go type is receiver, which calls its C function, and declares that C function in file.
func (file *goBindingFile) field(boundField describedField, name, receiver string) goBindingFunction {
	getter := goBindingFunction{Doc: boundField.Doc, Name: name, Receiver: receiver, Results: []string{file.goType(boundField.Type)}}
	if getter.Doc == "" {
		getter.Doc = name + " is the field " + boundField.Name + "."
	}
	file.prototype("void ", boundField.CName, append([]string{"uintptr_t recv"}, cgoOutParams(boundField.Type, "out0")...))
	declarations, args, value := file.goOut(boundField.Type, "out0")
	getter.Statements = append(declarations, fmt.Sprintf("C.%s(%s)", boundField.CName, strings.Join(append([]string{"recv.handle.use()"}, args...), ", ")), "return "+value)
	return getter
}
