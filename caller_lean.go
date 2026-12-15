package crossbind

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"text/template"
	"unicode"
)

// The binding, in Lean 4, written with templates/binding.lean.tmpl and templates/binding.c.tmpl from a leanBindingFile. Lean calls C only through functions that take and return its own objects, so the binding is two files: the Lean declarations, each an @[extern] opaque, and the C glue, which turns the objects of Lean into the values that the C functions of the C export take, and their results back.
//
// Every function is in IO, as a function of the callee may do anything, and returns its error, a panic of it, or an error that a callback throws, as an IO error. A handle is an external object of Lean, which releases the handle when Lean frees it.

//go:embed templates/binding.lean.tmpl
var leanBindingTemplateText string

//go:embed templates/binding.c.tmpl
var leanGlueTemplateText string

var (
	leanBindingTemplate = newTemplate("binding.lean.tmpl", leanBindingTemplateText)
	leanGlueTemplate    = newTemplate("binding.c.tmpl", leanGlueTemplateText)
)

// leanBindingFile is what templates/binding.lean.tmpl and templates/binding.c.tmpl write.
type leanBindingFile struct {
	PkgPath, Prefix string
	// Language is the name of the language of the callee, such as Go.
	Language string
	// Namespace is the Lean namespace of the declarations.
	Namespace string
	// CExportDecls are the declarations of the C functions of the C export, other than <prefix>_free, which the C glue calls.
	CExportDecls []string
	Handles      []leanHandle
	// Decls are the Lean declarations of the functions, then of the getters and the methods of the handle types, in the order of the types.
	Decls []leanDecl
	// Glue is the C functions that the declarations name, with the trampolines of their callbacks.
	Glue []leanGlueFunction
	// WindowsMainStackKB is, on Windows, the size in KiB, as LEAN_STACK_SIZE_KB takes it, that the stack of the thread that Lean runs main on is made, for the callee to take calls from it; left as Lean makes it if 0.
	WindowsMainStackKB uint64
}

// leanMainStackKB is the size in KiB of the stack that Lean is to make for main so that it is no larger than maxStackSize in bytes, or 0 for no limit. Lean adds a little to the size that it is given, so it is given half.
func leanMainStackKB(maxStackSize uint64) uint64 {
	return maxStackSize / 2 >> 10
}

// leanHandle is the Lean type of a handle type, an external object whose class the C glue registers when it is first needed.
type leanHandle struct {
	Name, Doc string
	// CPrefix is the prefix of the C functions of the type in the C export.
	CPrefix string
	// GluePrefix is the prefix of the C names of the type in the C glue.
	GluePrefix string
}

// leanDecl is the Lean declaration of a C function of the C glue: for a function of the callee, a method, or the getter of a field.
type leanDecl struct {
	Doc, Name string
	// CName is the C function of the C glue that @[extern] names.
	CName      string
	Params     []string
	ReturnType string
}

// leanGlueFunction is a C function of the C glue, which takes and returns objects of Lean, with the trampolines that it passes for callbacks.
type leanGlueFunction struct {
	Name        string
	Params      []string
	Trampolines []leanTrampoline
	// Body is the statements, which end in a return.
	Body []string
}

// leanTrampoline is the C function that the callee calls for a callback, and that applies the closure of Lean in the crossbind_callback that its data points to.
type leanTrampoline struct {
	Name   string
	Params []string
	// Apply is the expression that applies the closure to the arguments, objects of Lean, and the world last, giving the result of IO.
	Apply string
}

// leanScalar is how a scalar goes across to Lean: as leanType in Lean, which passes it to the C glue unboxed as abiType, and boxes it with box, a format of one value, where it is an object, as in a tuple, the result of IO, or an argument of a closure.
type leanScalar struct {
	leanType, abiType, box string
}

// leanScalars are the Lean types of the scalars, keyed by their names. Int8 to Int64 are passed as the unsigned integers of their widths.
var leanScalars = map[string]leanScalar{
	"bool": {"Bool", "uint8_t", "lean_box(%s)"},
	"i8":   {"Int8", "uint8_t", "lean_box((uint8_t)%s)"},
	"i16":  {"Int16", "uint16_t", "lean_box((uint16_t)%s)"},
	"i32":  {"Int32", "uint32_t", "lean_box_uint32((uint32_t)%s)"},
	"i64":  {"Int64", "uint64_t", "lean_box_uint64((uint64_t)%s)"},
	"u8":   {"UInt8", "uint8_t", "lean_box(%s)"},
	"u16":  {"UInt16", "uint16_t", "lean_box(%s)"},
	"u32":  {"UInt32", "uint32_t", "lean_box_uint32(%s)"},
	"u64":  {"UInt64", "uint64_t", "lean_box_uint64(%s)"},
	"f32":  {"Float32", "float", "lean_box_float32(%s)"},
	"f64":  {"Float", "double", "lean_box_float(%s)"},
}

// leanScalarOf is the Lean type of the scalar of scalarType.
func leanScalarOf(scalarType describedType) leanScalar {
	return leanScalars[scalarType.Scalar]
}

// leanKeywords are the keywords of Lean 4 that a name may collide with, which are written in guillemets, «», where they are names.
var leanKeywords = map[string]bool{
	"abbrev": true, "at": true, "axiom": true, "break": true, "by": true, "calc": true, "catch": true, "class": true, "continue": true, "def": true, "deriving": true, "do": true, "else": true, "end": true, "example": true, "extends": true, "finally": true, "for": true, "from": true, "fun": true, "have": true, "if": true, "import": true, "in": true, "inductive": true, "instance": true, "let": true, "macro": true, "match": true, "mut": true, "mutual": true, "namespace": true, "noncomputable": true, "opaque": true, "open": true, "partial": true, "private": true, "protected": true, "return": true, "section": true, "show": true, "structure": true, "syntax": true, "then": true, "theorem": true, "try": true, "universe": true, "unless": true, "unsafe": true, "variable": true, "where": true, "with": true,
}

// leanName turns a name of the callee, such as "New", "Walk" or "HTTPServer" of Go, or "new_counter" of Rust, into a lowerCamelCase Lean one, "new", "walk", "httpServer" or "newCounter", as Lean names its functions. The words after underscores start in upper case, and the underscores between words are dropped; a name that starts or ends with one is left as it is.
func leanName(name string) string {
	if strings.Contains(name, "_") && !strings.HasPrefix(name, "_") && !strings.HasSuffix(name, "_") {
		words := strings.Split(name, "_")
		for i := 1; i < len(words); i++ {
			words[i] = capitalize(words[i])
		}
		name = strings.Join(words, "")
	}
	runes := []rune(name)
	// The upper-case letters that start the name, which are put in lower case: all of them if the name is upper case, as ID, or all but the one that starts the next word, as the S of HTTPServer.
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
	leanName := string(runes)
	if leanKeywords[leanName] {
		leanName = "«" + leanName + "»"
	}
	return leanName
}

// leanDocComment is the doc comment of Lean for text, whose "-/" would end it early.
func leanDocComment(text string) string {
	return strings.ReplaceAll(text, "-/", "- /")
}

// leanArgType is the Lean type of a parameter for a value of the type argType. The objects are borrowed, @&, for the call, so that the C glue does not release them.
func leanArgType(argType describedType) string {
	switch argType.Kind {
	case describedString:
		return "@& String"
	case describedBytes:
		return "@& ByteArray"
	case describedHandleOf:
		return "@& " + argType.Handle
	case describedCallback:
		var types []string
		for _, callbackParamType := range argType.Params {
			types = append(types, leanValueType(callbackParamType))
		}
		return "@& (" + strings.Join(append(types, "IO Unit"), " → ") + ")"
	default:
		return leanScalarOf(argType).leanType
	}
}

// leanValueType is the Lean type of a result, or of an argument of a callback, for a value of the type resultType.
func leanValueType(resultType describedType) string {
	switch resultType.Kind {
	case describedString:
		return "String"
	case describedBytes:
		return "ByteArray"
	case describedHandleOf:
		return resultType.Handle
	default:
		return leanScalarOf(resultType).leanType
	}
}

// cexportCArgParams is the C parameters of a C function of the C export for an argument of the type argType, as goParams has them, for the C glue to declare it.
func cexportCArgParams(argType describedType, name string) []string {
	switch argType.Kind {
	case describedString:
		return []string{"const char *" + name, "size_t " + name + "_len"}
	case describedBytes:
		return []string{"const void *" + name, "size_t " + name + "_len"}
	case describedHandleOf:
		return []string{"uintptr_t " + name}
	case describedCallback:
		return []string{"void (*" + name + ")(" + strings.Join(callbackCParamTypes(argType), ", ") + ")", "void *" + name + "_data"}
	default:
		return []string{cScalarTypes[argType.Scalar] + " " + name}
	}
}

// cexportCOutParams is the C parameters of a C function of the C export that take a result of the type resultType, as goOutParams has them.
func cexportCOutParams(resultType describedType, name string) []string {
	switch resultType.Kind {
	case describedString:
		return []string{"char **" + name, "size_t *" + name + "_len"}
	case describedBytes:
		return []string{"void **" + name, "size_t *" + name + "_len"}
	case describedHandleOf:
		return []string{"uintptr_t *" + name}
	default:
		return []string{cScalarTypes[resultType.Scalar] + " *" + name}
	}
}

// callbackCParamTypes is the types of the parameters of the C function of a callback of the type callbackType, which gets the data of the callback first, as the C export declares it.
func callbackCParamTypes(callbackType describedType) []string {
	paramTypes := []string{"void *"}
	for i, callbackParamType := range callbackType.Params {
		for _, cParam := range callbackParamType.callbackCParams(fmt.Sprintf("x%d", i)) {
			// The type of the parameter, before its name, such as size_t in size_t x0_len, or const char * in const char *x0.
			paramTypes = append(paramTypes, strings.TrimSpace(cParam[:strings.LastIndexAny(cParam, " *")+1]))
		}
	}
	return paramTypes
}

// leanBox is the expression of the object of Lean for the C value in the variable name, of the type boxedType, which a string or bytes is copied into.
func leanBox(boxedType describedType, name string) string {
	switch boxedType.Kind {
	case describedString:
		return fmt.Sprintf("crossbind_copy_string(%s, %s_len)", name, name)
	case describedBytes:
		return fmt.Sprintf("crossbind_copy_bytes(%s, %s_len)", name, name)
	default:
		return fmt.Sprintf(leanScalarOf(boxedType).box, name)
	}
}

// leanTuple is the expression of the object of the tuple of the objects items, nested to the right as the product types of Lean are, or of the item itself if there is one, or of () if there are none.
func leanTuple(items []string) string {
	if len(items) == 0 {
		return "lean_box(0)"
	}
	tuple := items[len(items)-1]
	for i := len(items) - 2; i >= 0; i-- {
		tuple = fmt.Sprintf("crossbind_pair(%s, %s)", items[i], tuple)
	}
	return tuple
}

// generateLeanBinding writes the binding in Lean of the callee that description describes, in the namespace namespace: the Lean declarations, and the C glue that they call.
func generateLeanBinding(description *calleeDescription, namespace string) (lean, glue []byte) {
	file := &leanBindingFile{PkgPath: description.Callee.Package, Prefix: description.Prefix, Language: calleeLanguages[description.Callee.Language].name, Namespace: namespace, WindowsMainStackKB: leanMainStackKB(description.WindowsMaxStackSize)}
	for _, handle := range description.Handles {
		leanHandle := leanHandle{Name: handle.Name, Doc: leanDocComment(handle.Doc), CPrefix: handle.CName, GluePrefix: description.Prefix + "_lean_" + handle.Name}
		file.CExportDecls = append(file.CExportDecls, fmt.Sprintf("void %s_free(uintptr_t recv);", leanHandle.CPrefix))
		file.Handles = append(file.Handles, leanHandle)
	}
	for _, boundFunc := range description.Funcs {
		file.function(boundFunc, nil)
	}
	for i, handle := range description.Handles {
		for _, boundField := range handle.Fields {
			file.field(&file.Handles[i], boundField)
		}
		for _, method := range handle.Methods {
			file.function(method, &handle)
		}
	}
	return executeLeanTemplate(leanBindingTemplate, file), executeLeanTemplate(leanGlueTemplate, file)
}

// executeLeanTemplate writes file with tmpl, ending it in one newline.
func executeLeanTemplate(tmpl *template.Template, file *leanBindingFile) []byte {
	var out bytes.Buffer
	// The data is made here and the template parsed when the program starts, so an error would be a bug of either.
	if err := tmpl.Execute(&out, file); err != nil {
		panic(err)
	}
	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

// function declares boundFunc in Lean, a method of the handle type receiver unless it is nil, and writes the C function of the C glue that calls its C function in the C export, which it declares too.
func (file *leanBindingFile) function(boundFunc describedFunction, receiver *describedHandle) {
	cexportName := boundFunc.CName
	glueName := file.Prefix + "_lean_" + strings.TrimPrefix(cexportName, file.Prefix+"_")
	decl := leanDecl{Doc: boundFunc.Doc, Name: leanName(boundFunc.Name), CName: glueName}
	if decl.Doc == "" {
		decl.Doc = "Call " + boundFunc.Name + "."
	}
	glueFunc := leanGlueFunction{Name: glueName}
	var cexportParams, args, callbacks []string
	if receiver != nil {
		// A method is declared in the namespace of its type, so that it can be called as x.method.
		decl.Name = receiver.Name + "." + decl.Name
		decl.Params = append(decl.Params, "(self : @& "+receiver.Name+")")
		glueFunc.Params = append(glueFunc.Params, "b_lean_obj_arg self")
		cexportParams = append(cexportParams, "uintptr_t recv")
		args = append(args, "crossbind_handle(self)")
	}
	for _, boundParam := range boundFunc.Params {
		paramType := boundParam.Type
		// The C names are prefixed, as a name of the callee may be a keyword of C, such as char.
		name := "arg_" + boundParam.Name
		decl.Params = append(decl.Params, fmt.Sprintf("(%s : %s)", leanName(boundParam.Name), leanArgType(paramType)))
		cexportParams = append(cexportParams, cexportCArgParams(paramType, name)...)
		switch paramType.Kind {
		case describedString:
			glueFunc.Params = append(glueFunc.Params, "b_lean_obj_arg "+name)
			// The size of a string of Lean counts its terminating NUL.
			args = append(args, fmt.Sprintf("lean_string_cstr(%s)", name), fmt.Sprintf("lean_string_size(%s) - 1", name))
		case describedBytes:
			glueFunc.Params = append(glueFunc.Params, "b_lean_obj_arg "+name)
			args = append(args, fmt.Sprintf("lean_sarray_cptr(%s)", name), fmt.Sprintf("lean_sarray_size(%s)", name))
		case describedHandleOf:
			glueFunc.Params = append(glueFunc.Params, "b_lean_obj_arg "+name)
			args = append(args, fmt.Sprintf("crossbind_handle(%s)", name))
		case describedCallback:
			glueFunc.Params = append(glueFunc.Params, "b_lean_obj_arg "+name)
			// The closure is passed with the error that it may throw, which ends the calls of it and is returned when the call returns.
			callbackVar := "callback_" + boundParam.Name
			glueFunc.Body = append(glueFunc.Body, fmt.Sprintf("crossbind_callback %s = {%s, NULL};", callbackVar, name))
			glueTrampoline := leanCallbackTrampoline(paramType, glueName+"_"+boundParam.Name+"_call")
			glueFunc.Trampolines = append(glueFunc.Trampolines, glueTrampoline)
			args = append(args, glueTrampoline.Name, "&"+callbackVar)
			callbacks = append(callbacks, callbackVar)
		default:
			glueFunc.Params = append(glueFunc.Params, leanScalarOf(paramType).abiType+" "+name)
			args = append(args, fmt.Sprintf("(%s)%s", cScalarTypes[paramType.Scalar], name))
		}
	}
	var resultTypes, resultValues []string
	for i, resultType := range boundFunc.Results {
		outName := fmt.Sprintf("out%d", i)
		cexportParams = append(cexportParams, cexportCOutParams(resultType, outName)...)
		resultTypes = append(resultTypes, leanValueType(resultType))
		locals, outArgs, resultValue := leanOut(resultType, file.Prefix, outName)
		glueFunc.Body = append(glueFunc.Body, locals...)
		args = append(args, outArgs...)
		resultValues = append(resultValues, resultValue)
	}
	decl.ReturnType = "IO " + leanTupleType(resultTypes)
	if len(glueFunc.Params) == 0 {
		glueFunc.Params = []string{"void"}
	}
	if len(cexportParams) == 0 {
		cexportParams = []string{"void"}
	}
	call := fmt.Sprintf("%s(%s);", cexportName, strings.Join(args, ", "))
	// The first error that a callback threw, if any.
	callbackError := "NULL"
	if len(callbacks) > 0 {
		callbackError = "callback_error"
	}
	if boundFunc.ReturnsError {
		file.CExportDecls = append(file.CExportDecls, fmt.Sprintf("char *%s(%s);", cexportName, strings.Join(cexportParams, ", ")))
		glueFunc.Body = append(glueFunc.Body, "char *err = "+call)
	} else {
		file.CExportDecls = append(file.CExportDecls, fmt.Sprintf("void %s(%s);", cexportName, strings.Join(cexportParams, ", ")))
		glueFunc.Body = append(glueFunc.Body, call)
	}
	if len(callbacks) > 0 {
		glueFunc.Body = append(glueFunc.Body, "lean_object *callback_error = NULL;")
		for _, callbackVar := range callbacks {
			glueFunc.Body = append(glueFunc.Body, fmt.Sprintf("callback_error = crossbind_first_error(callback_error, %s.error);", callbackVar))
		}
	}
	if boundFunc.ReturnsError {
		// The results are not stored if there is an error.
		glueFunc.Body = append(glueFunc.Body, fmt.Sprintf("if (err != NULL) return crossbind_error(err, %s);", callbackError))
	}
	glueFunc.Body = append(glueFunc.Body, fmt.Sprintf("return crossbind_ok(%s, %s);", leanTuple(resultValues), callbackError))
	decl.Doc = leanDocComment(decl.Doc)
	file.Decls = append(file.Decls, decl)
	file.Glue = append(file.Glue, glueFunc)
}

// leanOut is how the C glue takes a result of the type resultType from the C function of the C export of the prefix through the out parameters name: the statements that declare the variables, the arguments that point to them, and the expression of the object of Lean, which takes over what the C export allocated.
func leanOut(resultType describedType, prefix, name string) (locals, args []string, value string) {
	switch resultType.Kind {
	case describedString:
		return []string{fmt.Sprintf("char *%s = NULL;", name), fmt.Sprintf("size_t %s_len = 0;", name)},
			[]string{"&" + name, "&" + name + "_len"},
			fmt.Sprintf("crossbind_take_string(%s, %s_len)", name, name)
	case describedBytes:
		return []string{fmt.Sprintf("void *%s = NULL;", name), fmt.Sprintf("size_t %s_len = 0;", name)},
			[]string{"&" + name, "&" + name + "_len"},
			fmt.Sprintf("crossbind_take_bytes(%s, %s_len)", name, name)
	case describedHandleOf:
		return []string{fmt.Sprintf("uintptr_t %s = 0;", name)},
			[]string{"&" + name},
			fmt.Sprintf("%s_lean_%s_external(%s)", prefix, resultType.Handle, name)
	default:
		return []string{fmt.Sprintf("%s %s = 0;", cScalarTypes[resultType.Scalar], name)},
			[]string{"&" + name},
			leanBox(resultType, name)
	}
}

// leanTupleType is the Lean type of the tuple of types, the type itself if there is one, or Unit if there are none.
func leanTupleType(types []string) string {
	switch len(types) {
	case 0:
		return "Unit"
	case 1:
		return types[0]
	default:
		return "(" + strings.Join(types, " × ") + ")"
	}
}

// leanCallbackTrampoline is the C function, named name, that the callee calls for a callback of the type callbackType, and that applies the closure of Lean to the arguments, boxed, and the world.
func leanCallbackTrampoline(callbackType describedType, name string) leanTrampoline {
	glueTrampoline := leanTrampoline{Name: name, Params: []string{"void *data"}}
	var args []string
	for i, callbackParamType := range callbackType.Params {
		paramName := fmt.Sprintf("x%d", i)
		glueTrampoline.Params = append(glueTrampoline.Params, callbackParamType.callbackCParams(paramName)...)
		// A string or bytes, which the callee lends for the call, is copied, as Lean may keep it.
		args = append(args, leanBox(callbackParamType, paramName))
	}
	args = append(args, "lean_io_mk_world()")
	// lean_apply_1 to lean_apply_16 take the arguments as they are, and lean_apply_n more of them in an array.
	if len(args) <= 16 {
		glueTrampoline.Apply = fmt.Sprintf("lean_apply_%d(callback->closure, %s)", len(args), strings.Join(args, ", "))
	} else {
		glueTrampoline.Apply = fmt.Sprintf("lean_apply_n(callback->closure, %d, (lean_object *[]){%s})", len(args), strings.Join(args, ", "))
	}
	return glueTrampoline
}

// field declares the getter of the field boundField of the type leanHandle in Lean, and writes the C function of the C glue that calls its C function in the C export, which it declares too.
func (file *leanBindingFile) field(leanHandle *leanHandle, boundField describedField) {
	cexportName := boundField.CName
	glueName := leanHandle.GluePrefix + "_" + boundField.Name
	file.CExportDecls = append(file.CExportDecls, fmt.Sprintf("void %s(uintptr_t recv, %s);", cexportName, strings.Join(cexportCOutParams(boundField.Type, "out0"), ", ")))
	decl := leanDecl{
		Doc:        boundField.Doc,
		Name:       leanHandle.Name + "." + leanName(boundField.Name),
		CName:      glueName,
		Params:     []string{"(self : @& " + leanHandle.Name + ")"},
		ReturnType: "IO " + leanValueType(boundField.Type),
	}
	if decl.Doc == "" {
		decl.Doc = "The field " + boundField.Name + "."
	}
	locals, outArgs, value := leanOut(boundField.Type, file.Prefix, "out0")
	glueFunc := leanGlueFunction{Name: glueName, Params: []string{"b_lean_obj_arg self"}, Body: locals}
	glueFunc.Body = append(glueFunc.Body,
		fmt.Sprintf("%s(%s);", cexportName, strings.Join(append([]string{"crossbind_handle(self)"}, outArgs...), ", ")),
		fmt.Sprintf("return crossbind_ok(%s, NULL);", value))
	decl.Doc = leanDocComment(decl.Doc)
	file.Decls = append(file.Decls, decl)
	file.Glue = append(file.Glue, glueFunc)
}
