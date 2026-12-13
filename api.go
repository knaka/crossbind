package crossbind

import "go/types"

// The API of the package, as far as it can be bound: what load finds, and what the generators write the C export and the binding of.

// api is all that is bound of the package.
type api struct {
	// pkgPath is the import path of the package, which the C export imports.
	pkgPath string
	// pkgName is the name of the package.
	pkgName string
	// prefix is put before the name of each C function of the C export, so that the names of several packages do not clash.
	prefix string
	// windowsMaxStackSize is, on Windows, the largest stack in bytes that a thread may have to call the C export, as the runtime of the callee requires; no limit if 0. A caller whose runtime makes larger stacks of its own makes them smaller.
	windowsMaxStackSize uint64
	funcs               []*function
	handles             []*handleType
}

// handleType is an exported struct type of the package, whose values the caller holds as handles.
type handleType struct {
	typeName *types.TypeName
	name     string
	doc      string
	// fields are bound as getters, read only.
	fields  []*field
	methods []*function
}

// field is an exported field of a handle type.
type field struct {
	name      string
	doc       string
	valueType valueType
}

// function is an exported function of the package, or a method of a handle type.
type function struct {
	name string
	doc  string
	// receiver is the handle type of a method, nil for a function.
	receiver *handleType
	params   []param
	// results are the results other than an error.
	results []valueType
	// returnsError tells that the last result is an error.
	returnsError bool
}

// cName is the name of the C function that calls boundFunc: <prefix>_<Function>, or <prefix>_<Type>_<Method> for a method.
func (boundFunc *function) cName(prefix string) string {
	if boundFunc.receiver != nil {
		return prefix + "_" + boundFunc.receiver.name + "_" + boundFunc.name
	}
	return prefix + "_" + boundFunc.name
}

type param struct {
	name      string
	valueType valueType
}

// kind is the way that a value crosses to the caller.
type kind int

const (
	// kindScalar is a bool or a number, passed as it is.
	kindScalar kind = iota
	// kindString is a string, passed as a pointer and a length.
	kindString
	// kindBytes is a []byte, passed as a pointer and a length.
	kindBytes
	// kindHandle is a value of a handle type, passed as a handle of runtime/cgo.
	kindHandle
	// kindCallback is a function, passed as a C function and a pointer to its data.
	kindCallback
)

// scalar is how a basic type of Go goes across: as cexportType in the C export, whose C functions cgo declares with its own names, cType in the callbacks, and rustType in Rust.
type scalar struct {
	goType, cexportType, cType, rustType string
}

var scalars = map[types.BasicKind]scalar{
	types.Bool:    {"bool", "bool", "bool", "bool"},
	types.Int:     {"int", "int64", "int64_t", "i64"},
	types.Int8:    {"int8", "int8", "int8_t", "i8"},
	types.Int16:   {"int16", "int16", "int16_t", "i16"},
	types.Int32:   {"int32", "int32", "int32_t", "i32"},
	types.Int64:   {"int64", "int64", "int64_t", "i64"},
	types.Uint:    {"uint", "uint64", "uint64_t", "u64"},
	types.Uint8:   {"uint8", "uint8", "uint8_t", "u8"},
	types.Uint16:  {"uint16", "uint16", "uint16_t", "u16"},
	types.Uint32:  {"uint32", "uint32", "uint32_t", "u32"},
	types.Uint64:  {"uint64", "uint64", "uint64_t", "u64"},
	types.Uintptr: {"uintptr", "uint64", "uint64_t", "u64"},
	types.Float32: {"float32", "float32", "float", "f32"},
	types.Float64: {"float64", "float64", "double", "f64"},
}

// valueType is how a value of a Go type crosses to the caller: its kind, and what the kind needs to know.
type valueType struct {
	kind kind
	// scalar is the types of a kindScalar.
	scalar scalar
	// handle is the handle type of a kindHandle.
	handle *handleType
	// pointer tells a handle of *T from one of T.
	pointer bool
	// callbackParams are the parameters of a kindCallback.
	callbackParams []valueType
}
