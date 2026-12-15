package crossbind

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"unicode"
)

// The binding, in Rust, written with templates/binding.rs.tmpl from a bindingFile.

//go:embed templates/binding.rs.tmpl
var bindingTemplateText string

var bindingTemplate = newTemplate("binding.rs.tmpl", bindingTemplateText)

// bindingFile is what templates/binding.rs.tmpl writes.
type bindingFile struct {
	PkgPath, Prefix, Link string
	// Language is the name of the language of the callee, such as Go, and Unit what the language calls a callee, such as package.
	Language, Unit string
	// FFI is the declarations of the C functions of the C export, other than <prefix>_free.
	FFI     []string
	Funcs   []bindingFunction
	Handles []bindingHandle
}

// bindingHandle is the Rust type of a handle type, which releases its handle when it is dropped.
type bindingHandle struct {
	Name, Doc string
	// CPrefix is the prefix of the C functions of the type.
	CPrefix string
	// Methods are the getters of the fields, then the methods.
	Methods []bindingFunction
}

// bindingFunction is the Rust function that calls a C function of the C export: for a function of the callee, a method, or the getter of a field.
type bindingFunction struct {
	Doc, Name string
	// Generics is the type parameters, with the angle brackets, if there are any.
	Generics string
	Params   []string
	// ReturnType is the type of the result, empty for ().
	ReturnType  string
	Trampolines []bindingTrampoline
	// Locals are the statements that declare the variables that the call stores the results in.
	Locals []string
	Call   string
	// ReturnsError tells that the C function returns an error message, which the function returns as an Error.
	ReturnsError bool
	// Value is the expression of the result, empty for ().
	Value string
}

// bindingTrampoline is the C function, generic over the type F of the closure, that the callee calls for a callback, and that calls the closure that its data points to.
type bindingTrampoline struct {
	Name string
	// ArgTypes are the types of the arguments of the closure, the bound of F.
	ArgTypes []string
	Params   []string
	// Conversions are the statements that turn the C parameters into the arguments of the closure.
	Conversions []string
	Args        []string
}

// rustKeywords are the keywords of Rust, reserved ones included, which cannot be names but as raw identifiers.
var rustKeywords = map[string]bool{
	"as": true, "async": true, "await": true, "break": true, "const": true, "continue": true, "crate": true, "dyn": true, "else": true, "enum": true, "extern": true, "false": true, "fn": true, "for": true, "gen": true, "if": true, "impl": true, "in": true, "let": true, "loop": true, "match": true, "mod": true, "move": true, "mut": true, "pub": true, "ref": true, "return": true, "static": true, "struct": true, "trait": true, "true": true, "type": true, "unsafe": true, "use": true, "where": true, "while": true,
	"abstract": true, "become": true, "box": true, "do": true, "final": true, "macro": true, "override": true, "priv": true, "try": true, "typeof": true, "unsized": true, "virtual": true, "yield": true,
}

// rustName turns a name of the callee, such as "New", "Walk" or "HTTPServer" of Go, or "new_counter" of Rust, into a snake_case Rust one, "new", "walk", "http_server" or "new_counter".
func rustName(name string) string {
	runes := []rune(name)
	var snake strings.Builder
	for i, char := range runes {
		// An underscore goes before an upper-case letter that starts a word: after a lower-case letter or a digit, as in NewCounter, or at the end of an acronym, before a lower-case letter, as the S of HTTPServer.
		if unicode.IsUpper(char) && i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				snake.WriteRune('_')
			}
		}
		snake.WriteRune(unicode.ToLower(char))
	}
	rustName := snake.String()
	switch {
	// These cannot be raw identifiers either.
	case rustName == "self" || rustName == "super" || rustName == "crate":
		rustName += "_"
	case rustKeywords[rustName]:
		rustName = "r#" + rustName
	}
	return rustName
}

// ffiParams is the parameters of the extern declaration for an argument of the type argType, named name, as goParams has them. callbackFFIType is the type of the C function of a callback.
func ffiParams(argType describedType, name, callbackFFIType string) []string {
	switch argType.Kind {
	case describedString:
		return []string{name + ": *const c_char", name + "_len: usize"}
	case describedBytes:
		return []string{name + ": *const c_void", name + "_len: usize"}
	case describedHandleOf:
		return []string{name + ": usize"}
	case describedCallback:
		return []string{name + ": " + callbackFFIType, name + "_data: *mut c_void"}
	default:
		return []string{name + ": " + argType.Scalar}
	}
}

// ffiOutParams is the parameters of the extern declaration that take a result of the type resultType, as goOutParams has them.
func ffiOutParams(resultType describedType, name string) []string {
	switch resultType.Kind {
	case describedString:
		return []string{name + ": *mut *mut c_char", name + "_len: *mut usize"}
	case describedBytes:
		return []string{name + ": *mut *mut c_void", name + "_len: *mut usize"}
	case describedHandleOf:
		return []string{name + ": *mut usize"}
	default:
		return []string{name + ": *mut " + resultType.Scalar}
	}
}

// callbackFFIParams is the parameters of a callback for a value of the type callbackParamType, as callbackCParams has them.
func callbackFFIParams(callbackParamType describedType, name string) []string {
	switch callbackParamType.Kind {
	case describedString:
		return []string{name + ": *const c_char", name + "_len: usize"}
	case describedBytes:
		return []string{name + ": *const c_void", name + "_len: usize"}
	default:
		return []string{name + ": " + callbackParamType.Scalar}
	}
}

// callbackFFIType is the type of the C function for a callback of the type callbackType, which gets the data of the callback first.
func callbackFFIType(callbackType describedType) string {
	paramTypes := []string{"*mut c_void"}
	for i, callbackParamType := range callbackType.Params {
		for _, ffiParam := range callbackFFIParams(callbackParamType, fmt.Sprintf("x%d", i)) {
			// The type of the parameter, after its name, such as usize in x0_len: usize.
			paramTypes = append(paramTypes, ffiParam[strings.Index(ffiParam, ": ")+2:])
		}
	}
	return "unsafe extern \"C\" fn(" + strings.Join(paramTypes, ", ") + ")"
}

// rustArgType is the type of a parameter of the binding, and of an argument of a closure for a callback, for a value of the type argType. The binding borrows what it passes.
func rustArgType(argType describedType) string {
	switch argType.Kind {
	case describedString:
		return "&str"
	case describedBytes:
		return "&[u8]"
	case describedHandleOf:
		return "&" + argType.Handle
	default:
		return argType.Scalar
	}
}

// rustResultType is the type of a result of the binding, for a value of the type resultType. The binding owns what it returns.
func rustResultType(resultType describedType) string {
	switch resultType.Kind {
	case describedString:
		return "String"
	case describedBytes:
		return "Vec<u8>"
	case describedHandleOf:
		return resultType.Handle
	default:
		return resultType.Scalar
	}
}

// generateRustBinding writes the binding in Rust of the callee that description describes, which links in the static library lib<link>.a.
func generateRustBinding(description *calleeDescription, link string) []byte {
	language := calleeLanguages[description.Callee.Language]
	file := &bindingFile{PkgPath: description.Callee.Package, Prefix: description.Prefix, Link: link, Language: language.name, Unit: language.unit}
	for _, boundFunc := range description.Funcs {
		file.Funcs = append(file.Funcs, file.function(boundFunc, false))
	}
	for _, handle := range description.Handles {
		rustHandle := bindingHandle{Name: handle.Name, Doc: handle.Doc, CPrefix: handle.CName}
		for _, boundField := range handle.Fields {
			rustHandle.Methods = append(rustHandle.Methods, file.field(boundField))
		}
		for _, method := range handle.Methods {
			rustHandle.Methods = append(rustHandle.Methods, file.function(method, true))
		}
		file.FFI = append(file.FFI, fmt.Sprintf("pub fn %s_free(recv: usize);", rustHandle.CPrefix))
		file.Handles = append(file.Handles, rustHandle)
	}
	var out bytes.Buffer
	// The data is made here and the template parsed when the program starts, so an error would be a bug of either.
	if err := bindingTemplate.Execute(&out, file); err != nil {
		panic(err)
	}
	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

// function is the Rust function that calls the C function of boundFunc, a method of a handle type if isMethod, and declares that C function in FFI.
func (file *bindingFile) function(boundFunc describedFunction, isMethod bool) bindingFunction {
	cName := boundFunc.CName
	rustFunc := bindingFunction{Doc: boundFunc.Doc, Name: rustName(boundFunc.Name), ReturnsError: boundFunc.ReturnsError}
	if rustFunc.Doc == "" {
		rustFunc.Doc = "Call " + boundFunc.Name + "."
	}
	var ffiParamList, generics, args []string
	if isMethod {
		ffiParamList = append(ffiParamList, "recv: usize")
		rustFunc.Params = append(rustFunc.Params, "&self")
		args = append(args, "self.handle")
	}
	for i, boundParam := range boundFunc.Params {
		name := rustName(boundParam.Name)
		ffiParamList = append(ffiParamList, ffiParams(boundParam.Type, "arg_"+boundParam.Name, callbackFFIType(boundParam.Type))...)
		switch boundParam.Type.Kind {
		case describedString, describedBytes:
			rustFunc.Params = append(rustFunc.Params, name+": "+rustArgType(boundParam.Type))
			args = append(args, name+".as_ptr().cast()", name+".len()")
		case describedHandleOf:
			rustFunc.Params = append(rustFunc.Params, name+": "+rustArgType(boundParam.Type))
			args = append(args, name+".handle")
		case describedCallback:
			// The closure is taken as a type parameter, so that its trampoline knows its type, and lent to the call through a pointer.
			typeParam := fmt.Sprintf("F%d", i)
			var closureArgTypes []string
			for _, callbackParamType := range boundParam.Type.Params {
				closureArgTypes = append(closureArgTypes, rustArgType(callbackParamType))
			}
			generics = append(generics, fmt.Sprintf("%s: FnMut(%s)", typeParam, strings.Join(closureArgTypes, ", ")))
			rustFunc.Params = append(rustFunc.Params, "mut "+name+": "+typeParam)
			rustTrampoline := trampoline(boundParam.Type, "trampoline_"+strings.TrimPrefix(name, "r#"))
			rustFunc.Trampolines = append(rustFunc.Trampolines, rustTrampoline)
			args = append(args, rustTrampoline.Name+"::<"+typeParam+">", "(&raw mut "+name+").cast()")
		default:
			rustFunc.Params = append(rustFunc.Params, name+": "+rustArgType(boundParam.Type))
			args = append(args, name)
		}
	}
	if len(generics) > 0 {
		rustFunc.Generics = "<" + strings.Join(generics, ", ") + ">"
	}
	var resultTypes, resultValues []string
	for i, resultType := range boundFunc.Results {
		outName := fmt.Sprintf("out%d", i)
		ffiParamList = append(ffiParamList, ffiOutParams(resultType, outName)...)
		resultTypes = append(resultTypes, rustResultType(resultType))
		locals, outArgs, resultValue := rustOut(resultType, outName)
		rustFunc.Locals = append(rustFunc.Locals, locals...)
		args = append(args, outArgs...)
		resultValues = append(resultValues, resultValue)
	}
	rustFunc.ReturnType = rustTuple(resultTypes)
	rustFunc.Value = rustTuple(resultValues)
	rustFunc.Call = fmt.Sprintf("ffi::%s(%s)", cName, strings.Join(args, ", "))
	ffiDecl := fmt.Sprintf("pub fn %s(%s)", cName, strings.Join(ffiParamList, ", "))
	if boundFunc.ReturnsError {
		ffiDecl += " -> *mut c_char"
		if rustFunc.ReturnType == "" {
			rustFunc.ReturnType = "Result<(), Error>"
		} else {
			rustFunc.ReturnType = "Result<" + rustFunc.ReturnType + ", Error>"
		}
	}
	file.FFI = append(file.FFI, ffiDecl+";")
	return rustFunc
}

// rustOut is how the binding takes a result of the type resultType from the C function through the out parameters name: the statements that declare the variables, the arguments that point to them, and the expression of the result.
func rustOut(resultType describedType, name string) (locals, args []string, value string) {
	switch resultType.Kind {
	case describedString:
		return []string{fmt.Sprintf("let mut %s: *mut c_char = std::ptr::null_mut();", name), fmt.Sprintf("let mut %s_len = 0usize;", name)},
			[]string{"&mut " + name, "&mut " + name + "_len"},
			fmt.Sprintf("unsafe { take_string(%s, %s_len) }", name, name)
	case describedBytes:
		return []string{fmt.Sprintf("let mut %s: *mut c_void = std::ptr::null_mut();", name), fmt.Sprintf("let mut %s_len = 0usize;", name)},
			[]string{"&mut " + name, "&mut " + name + "_len"},
			fmt.Sprintf("unsafe { take_bytes(%s, %s_len) }", name, name)
	case describedHandleOf:
		return []string{fmt.Sprintf("let mut %s = 0usize;", name)},
			[]string{"&mut " + name},
			fmt.Sprintf("%s::from_handle(%s)", resultType.Handle, name)
	default:
		return []string{fmt.Sprintf("let mut %s: %s = Default::default();", name, resultType.Scalar)},
			[]string{"&mut " + name},
			name
	}
}

// rustTuple is the tuple of items, the item itself if there is one, or empty for () if there are none.
func rustTuple(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	default:
		return "(" + strings.Join(items, ", ") + ")"
	}
}

// trampoline is the C function, named name, that the callee calls for a callback of the type callbackType.
func trampoline(callbackType describedType, name string) bindingTrampoline {
	rustTrampoline := bindingTrampoline{Name: name, Params: []string{"data: *mut c_void"}}
	for i, callbackParamType := range callbackType.Params {
		paramName := fmt.Sprintf("x%d", i)
		rustTrampoline.Params = append(rustTrampoline.Params, callbackFFIParams(callbackParamType, paramName)...)
		rustTrampoline.ArgTypes = append(rustTrampoline.ArgTypes, rustArgType(callbackParamType))
		// A string or bytes is borrowed from the callee for the call, not copied.
		switch callbackParamType.Kind {
		case describedString:
			rustTrampoline.Conversions = append(rustTrampoline.Conversions, fmt.Sprintf("let %s = unsafe { borrow_str(%s, %s_len) };", paramName, paramName, paramName))
			rustTrampoline.Args = append(rustTrampoline.Args, "&"+paramName)
		case describedBytes:
			rustTrampoline.Conversions = append(rustTrampoline.Conversions, fmt.Sprintf("let %s = unsafe { borrow_bytes(%s, %s_len) };", paramName, paramName, paramName))
			rustTrampoline.Args = append(rustTrampoline.Args, paramName)
		default:
			rustTrampoline.Args = append(rustTrampoline.Args, paramName)
		}
	}
	return rustTrampoline
}

// field is the getter of the field boundField of a handle type, which calls its C function, and declares that C function in FFI.
func (file *bindingFile) field(boundField describedField) bindingFunction {
	cName := boundField.CName
	file.FFI = append(file.FFI, fmt.Sprintf("pub fn %s(recv: usize, %s);", cName, strings.Join(ffiOutParams(boundField.Type, "out0"), ", ")))
	getter := bindingFunction{Doc: boundField.Doc, Name: rustName(boundField.Name), Params: []string{"&self"}, ReturnType: rustResultType(boundField.Type)}
	if getter.Doc == "" {
		getter.Doc = "The field " + boundField.Name + "."
	}
	locals, outArgs, value := rustOut(boundField.Type, "out0")
	getter.Locals = locals
	getter.Value = value
	getter.Call = fmt.Sprintf("ffi::%s(%s)", cName, strings.Join(append([]string{"self.handle"}, outArgs...), ", "))
	return getter
}
