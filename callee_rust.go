package crossbind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The extractor of a callee of Rust, which reads the library crate from the JSON that rustdoc writes of it, with the types that rustc has resolved, into a callee description.

// rustdocToolchain is the nightly toolchain that rustdoc JSON is written with, as only nightly writes it. It is pinned, as the format changes between versions, and .mise.toml installs it next to the stable toolchain: the two change together, with rustdocFormatVersion.
const rustdocToolchain = "nightly-2026-12-01"

// rustdocFormatVersion is the format_version of rustdoc JSON that rustdocToolchain writes, the only one that the extractor reads, as encoding/json would pass over a change of the format silently.
const rustdocFormatVersion = 61

// cargoMetadata is what the extractor reads of the output of cargo metadata.
type cargoMetadata struct {
	Packages []struct {
		Name         string `json:"name"`
		ManifestPath string `json:"manifest_path"`
		Targets      []struct {
			Name string   `json:"name"`
			Kind []string `json:"kind"`
		} `json:"targets"`
	} `json:"packages"`
	TargetDirectory string `json:"target_directory"`
}

// loadRust reads the library crate of the Cargo package in the directory crateDir, with cargo and the rustdoc of rustdocToolchain, and describes what can be bound of it, warning of what cannot. The C functions are prefixed with prefix, the name of the crate by default.
func loadRust(crateDir, prefix string, warn func(format string, args ...any)) (*calleeDescription, error) {
	manifestPath, err := filepath.Abs(filepath.Join(crateDir, "Cargo.toml"))
	if err != nil {
		return nil, err
	}
	metadataJSON, err := runCargo("metadata", "--no-deps", "--format-version", "1", "--manifest-path", manifestPath)
	if err != nil {
		return nil, err
	}
	var metadata cargoMetadata
	if err := json.Unmarshal(metadataJSON, &metadata); err != nil {
		return nil, fmt.Errorf("reading the output of cargo metadata: %w", err)
	}
	// The package of the manifest, which may be one of the members of a workspace, and the name of its library crate.
	var cargoPackage, crateName string
	for _, pkg := range metadata.Packages {
		if pkg.ManifestPath != manifestPath {
			continue
		}
		cargoPackage = pkg.Name
		for _, target := range pkg.Targets {
			for _, kind := range target.Kind {
				if kind == "lib" || kind == "rlib" {
					// As rustc names the crate, and rustdoc its JSON.
					crateName = strings.ReplaceAll(target.Name, "-", "_")
				}
			}
		}
	}
	if cargoPackage == "" {
		return nil, fmt.Errorf("cargo metadata does not list the package of %s", manifestPath)
	}
	if crateName == "" {
		return nil, fmt.Errorf("the package %s has no library crate", cargoPackage)
	}
	if _, err := runCargo("+"+rustdocToolchain, "rustdoc", "--lib", "--manifest-path", manifestPath, "--", "-Z", "unstable-options", "--output-format", "json"); err != nil {
		return nil, err
	}
	crateJSON, err := os.ReadFile(filepath.Join(metadata.TargetDirectory, "doc", crateName+".json"))
	if err != nil {
		return nil, err
	}
	var crate rustdocCrate
	if err := json.Unmarshal(crateJSON, &crate); err != nil {
		return nil, fmt.Errorf("reading the rustdoc JSON of %s: %w", crateName, err)
	}
	if crate.FormatVersion != rustdocFormatVersion {
		return nil, fmt.Errorf("the rustdoc JSON of %s is of format version %d, not %d, which %s writes", crateName, crate.FormatVersion, rustdocFormatVersion, rustdocToolchain)
	}
	if prefix == "" {
		prefix = crateName
	}
	description := &calleeDescription{
		Version: calleeDescriptionVersion,
		Callee:  calleeOrigin{Language: "rust", Package: filepath.ToSlash(filepath.Clean(crateDir)), Name: crateName},
		Prefix:  prefix,
		Handles: []describedHandle{},
		Funcs:   []describedFunction{},
		CExport: &calleeCExport{CargoPackage: cargoPackage},
	}
	describeRustCrate(&crate, description, warn)
	return description, nil
}

// runCargo runs cargo with args, and returns its standard output, or an error with its standard error.
func runCargo(args ...string) ([]byte, error) {
	command := exec.Command("cargo", args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdout, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("cargo %s: %w\n%s", strings.Join(args, " "), err, stderr.Bytes())
	}
	return stdout, nil
}

// The parts of rustdoc JSON that the extractor reads, of the format of rustdocFormatVersion.

// rustdocID is the id of an item of the crate, or of one that it refers to.
type rustdocID uint32

type rustdocCrate struct {
	FormatVersion int                       `json:"format_version"`
	Root          rustdocID                 `json:"root"`
	Index         map[rustdocID]rustdocItem `json:"index"`
	// Paths are the full paths of the items that the crate refers to, its own and those of other crates, such as alloc::string::String.
	Paths map[rustdocID]struct {
		Path []string `json:"path"`
	} `json:"paths"`
}

type rustdocItem struct {
	ID   rustdocID `json:"id"`
	Name *string   `json:"name"`
	// Visibility is "public", "default", "crate", or an object for pub(in path).
	Visibility json.RawMessage `json:"visibility"`
	Docs       *string         `json:"docs"`
	Inner      rustdocInner    `json:"inner"`
}

// name is the name of the item, empty if it has none, as an impl.
func (item *rustdocItem) name() string {
	if item.Name == nil {
		return ""
	}
	return *item.Name
}

// doc is the doc comment of the item, empty if it has none.
func (item *rustdocItem) doc() string {
	if item.Docs == nil {
		return ""
	}
	return strings.TrimSpace(*item.Docs)
}

// public tells whether the item is pub.
func (item *rustdocItem) public() bool {
	return string(item.Visibility) == `"public"`
}

// rustdocInner is what the item is, of which one field is set.
type rustdocInner struct {
	Module *struct {
		Items []rustdocID `json:"items"`
	} `json:"module"`
	Struct *struct {
		// Kind is "unit", or an object with tuple or plain.
		Kind     json.RawMessage `json:"kind"`
		Generics rustdocGenerics `json:"generics"`
		Impls    []rustdocID     `json:"impls"`
	} `json:"struct"`
	StructField *rustdocType `json:"struct_field"`
	Function    *struct {
		Sig struct {
			Inputs      []rustdocInput `json:"inputs"`
			Output      *rustdocType   `json:"output"`
			IsCVariadic bool           `json:"is_c_variadic"`
		} `json:"sig"`
		Generics rustdocGenerics `json:"generics"`
		Header   struct {
			IsUnsafe bool `json:"is_unsafe"`
			IsAsync  bool `json:"is_async"`
		} `json:"header"`
	} `json:"function"`
	Impl *struct {
		// Trait is null for an inherent impl.
		Trait       json.RawMessage `json:"trait"`
		IsSynthetic bool            `json:"is_synthetic"`
		// BlanketImpl is null but for an impl for every T, as impl<T> From<T> for T.
		BlanketImpl json.RawMessage `json:"blanket_impl"`
		Items       []rustdocID     `json:"items"`
	} `json:"impl"`
	Use       json.RawMessage `json:"use"`
	Enum      json.RawMessage `json:"enum"`
	Union     json.RawMessage `json:"union"`
	TypeAlias json.RawMessage `json:"type_alias"`
	Trait     json.RawMessage `json:"trait"`
}

type rustdocGenerics struct {
	Params []struct {
		Name string `json:"name"`
		// Kind has one of lifetime, type and const.
		Kind struct {
			Type *struct {
				// IsSynthetic tells a parameter that impl Trait in an argument makes.
				IsSynthetic bool `json:"is_synthetic"`
			} `json:"type"`
			Const json.RawMessage `json:"const"`
		} `json:"kind"`
	} `json:"params"`
	WherePredicates []json.RawMessage `json:"where_predicates"`
}

// generic tells whether the generics have parameters of types or of constants, other than those of impl Trait in arguments, or where clauses.
func (generics *rustdocGenerics) generic() bool {
	for _, param := range generics.Params {
		if (param.Kind.Type != nil && !param.Kind.Type.IsSynthetic) || param.Kind.Const != nil {
			return true
		}
	}
	return len(generics.WherePredicates) > 0
}

// rustdocInput is a parameter of a function, which rustdoc writes as an array of its name and its type.
type rustdocInput struct {
	Name string
	Type rustdocType
}

func (input *rustdocInput) UnmarshalJSON(data []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[0], &input.Name); err != nil {
		return err
	}
	return json.Unmarshal(pair[1], &input.Type)
}

// rustdocType is a type, of which one field is set, or none for a kind of type that the extractor does not read.
type rustdocType struct {
	Primitive    *string             `json:"primitive"`
	Generic      *string             `json:"generic"`
	ResolvedPath *rustdocPathType    `json:"resolved_path"`
	BorrowedRef  *rustdocBorrowedRef `json:"borrowed_ref"`
	Slice        *rustdocType        `json:"slice"`
	Tuple        *[]rustdocType      `json:"tuple"`
	ImplTrait    []struct {
		TraitBound *struct {
			Trait rustdocPathType `json:"trait"`
		} `json:"trait_bound"`
	} `json:"impl_trait"`
	DynTrait *struct {
		Traits []struct {
			Trait rustdocPathType `json:"trait"`
		} `json:"traits"`
	} `json:"dyn_trait"`
}

type rustdocBorrowedRef struct {
	IsMutable bool        `json:"is_mutable"`
	Type      rustdocType `json:"type"`
}

// rustdocPathType is a type or a trait named by its path, with its arguments.
type rustdocPathType struct {
	Path string    `json:"path"`
	ID   rustdocID `json:"id"`
	Args *struct {
		AngleBracketed *struct {
			Args []struct {
				// Type is nil for an argument that is a lifetime or a constant.
				Type *rustdocType `json:"type"`
			} `json:"args"`
		} `json:"angle_bracketed"`
		// Parenthesized is the arguments of Fn, FnMut and FnOnce.
		Parenthesized *struct {
			Inputs []rustdocType `json:"inputs"`
			Output *rustdocType  `json:"output"`
		} `json:"parenthesized"`
	} `json:"args"`
}

// typeArgs is the arguments of the type that are types, as T of Vec<T>.
func (pathType *rustdocPathType) typeArgs() []rustdocType {
	var types []rustdocType
	if pathType.Args != nil && pathType.Args.AngleBracketed != nil {
		for _, arg := range pathType.Args.AngleBracketed.Args {
			if arg.Type != nil {
				types = append(types, *arg.Type)
			}
		}
	}
	return types
}

// rustScalars are the scalars of the primitive types of Rust: by the names of their widths, with the Rust type where it is not the one of the width, as isize and usize are widened to 64 bits as int and uint of Go are.
var rustScalars = map[string]struct{ name, rustType string }{
	"bool":  {"bool", ""},
	"i8":    {"i8", ""},
	"i16":   {"i16", ""},
	"i32":   {"i32", ""},
	"i64":   {"i64", ""},
	"isize": {"i64", "isize"},
	"u8":    {"u8", ""},
	"u16":   {"u16", ""},
	"u32":   {"u32", ""},
	"u64":   {"u64", ""},
	"usize": {"u64", "usize"},
	"f32":   {"f32", ""},
	"f64":   {"f64", ""},
}

// rustMapper maps the types of the crate to how they cross the C ABI, and its functions and methods to what is bound of them.
type rustMapper struct {
	crate *rustdocCrate
	// handles are the structs that are bound as handle types, by their ids.
	handles map[rustdocID]string
}

// path is the full path of the item id, such as alloc::string::String, empty if the crate does not know it.
func (mapper *rustMapper) path(id rustdocID) string {
	return strings.Join(mapper.crate.Paths[id].Path, "::")
}

// describeRustCrate describes into description what can be bound of the items at the root of crate, warning of what cannot: its public structs, as handle types with their public fields and the methods of their inherent impls, and its public functions, each in the order of their names, but the fields in the order of their declarations.
func describeRustCrate(crate *rustdocCrate, description *calleeDescription, warn func(format string, args ...any)) {
	mapper := &rustMapper{crate: crate, handles: map[rustdocID]string{}}
	root := crate.Index[crate.Root]
	if root.Inner.Module == nil {
		return
	}
	var structs, funcs []rustdocItem
	for _, id := range root.Inner.Module.Items {
		item := crate.Index[id]
		if !item.public() && item.Inner.Use == nil {
			continue
		}
		switch inner := item.Inner; {
		case inner.Struct != nil:
			if inner.Struct.Generics.generic() {
				warn("skipping type %s: generic types are not bound", item.name())
				continue
			}
			mapper.handles[item.ID] = item.name()
			structs = append(structs, item)
		case inner.Function != nil:
			funcs = append(funcs, item)
		case inner.Enum != nil || inner.Union != nil || inner.TypeAlias != nil:
			warn("skipping type %s: only structs are bound", item.name())
		case inner.Trait != nil:
			warn("skipping trait %s: traits are not bound", item.name())
		case inner.Module != nil:
			warn("skipping module %s: the items of modules are not bound yet", item.name())
		case inner.Use != nil:
			warn("skipping a use at the root: re-exports are not bound yet")
		}
	}
	sort.Slice(structs, func(i, j int) bool { return structs[i].name() < structs[j].name() })
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].name() < funcs[j].name() })
	for _, item := range structs {
		description.Handles = append(description.Handles, mapper.handle(&item, description.Prefix, warn))
	}
	for _, item := range funcs {
		boundFunc, err := mapper.function(&item, description.Prefix, nil)
		if err != nil {
			warn("skipping func %s: %v", item.name(), err)
			continue
		}
		description.Funcs = append(description.Funcs, boundFunc)
	}
}

// handle describes the struct item as a handle type, with its public fields and the public methods of its inherent impls, warning of those that cannot be bound.
func (mapper *rustMapper) handle(item *rustdocItem, prefix string, warn func(format string, args ...any)) describedHandle {
	handle := describedHandle{Name: item.name(), Doc: item.doc(), CName: prefix + "_" + item.name(), Fields: []describedField{}, Methods: []describedFunction{}}
	// The fields of a struct with named fields, which are listed but for the private ones; a unit or tuple struct has none that are bound.
	var kind struct {
		Plain *struct {
			Fields []rustdocID `json:"fields"`
		} `json:"plain"`
	}
	if json.Unmarshal(item.Inner.Struct.Kind, &kind) == nil && kind.Plain != nil {
		for _, id := range kind.Plain.Fields {
			fieldItem := mapper.crate.Index[id]
			if !fieldItem.public() || fieldItem.Inner.StructField == nil {
				continue
			}
			fieldType, err := mapper.resultType(*fieldItem.Inner.StructField)
			// A getter of a handle would have to hand out a handle of a value inside another one, which is not done yet.
			if err == nil && fieldType.Kind == describedHandleOf {
				err = errors.New("a field of a struct type is not bound yet")
			}
			if err != nil {
				warn("skipping field %s.%s: %v", handle.Name, fieldItem.name(), err)
				continue
			}
			handle.Fields = append(handle.Fields, describedField{Name: fieldItem.name(), Doc: fieldItem.doc(), CName: handle.CName + "_" + fieldItem.name(), Type: fieldType})
		}
	}
	// The methods of the inherent impls, as impl Counter { ... }, rather than those of traits.
	for _, implID := range item.Inner.Struct.Impls {
		impl := mapper.crate.Index[implID].Inner.Impl
		if impl == nil || !isJSONNull(impl.Trait) || impl.IsSynthetic || !isJSONNull(impl.BlanketImpl) {
			continue
		}
		for _, methodID := range impl.Items {
			methodItem := mapper.crate.Index[methodID]
			if methodItem.Inner.Function == nil || !methodItem.public() {
				continue
			}
			method, err := mapper.function(&methodItem, prefix, &handle)
			if err != nil {
				warn("skipping method %s.%s: %v", handle.Name, methodItem.name(), err)
				continue
			}
			handle.Methods = append(handle.Methods, method)
		}
	}
	sort.Slice(handle.Methods, func(i, j int) bool { return handle.Methods[i].Name < handle.Methods[j].Name })
	return handle
}

// isJSONNull tells whether raw is null, or not there.
func isJSONNull(raw json.RawMessage) bool {
	return len(raw) == 0 || string(raw) == "null"
}

// function describes the function item, a method of receiver unless it is nil, if all the types of its signature can go across. Every function returns an error, as any may panic.
func (mapper *rustMapper) function(item *rustdocItem, prefix string, receiver *describedHandle) (describedFunction, error) {
	rustFunc := item.Inner.Function
	switch {
	case rustFunc.Header.IsAsync:
		return describedFunction{}, errors.New("async functions are not bound")
	case rustFunc.Header.IsUnsafe:
		return describedFunction{}, errors.New("unsafe functions are not bound")
	case rustFunc.Sig.IsCVariadic:
		return describedFunction{}, errors.New("variadic functions are not bound")
	case rustFunc.Generics.generic():
		return describedFunction{}, errors.New("generic functions are not bound")
	}
	described := describedFunction{Name: item.name(), Doc: item.doc(), CName: prefix + "_" + item.name(), Params: []describedParam{}, Results: []describedType{}, ReturnsError: true, CExport: &describedFunctionCExport{}}
	inputs := rustFunc.Sig.Inputs
	if receiver != nil {
		described.CName = receiver.CName + "_" + item.name()
		if len(inputs) == 0 || inputs[0].Name != "self" {
			return describedFunction{}, errors.New("associated functions without self are not bound yet")
		}
		self := inputs[0].Type
		switch {
		case self.BorrowedRef != nil && self.BorrowedRef.Type.Generic != nil && *self.BorrowedRef.Type.Generic == "Self":
			described.CExport.ReceiverRef = "&"
			if self.BorrowedRef.IsMutable {
				described.CExport.ReceiverRef = "&mut"
			}
		case self.Generic != nil && *self.Generic == "Self":
			return describedFunction{}, errors.New("a method that takes self is not bound yet")
		default:
			return describedFunction{}, fmt.Errorf("the receiver %s is not supported", mapper.typeString(self))
		}
		inputs = inputs[1:]
	}
	for i, input := range inputs {
		paramType, err := mapper.paramType(input.Type)
		if err != nil {
			return describedFunction{}, fmt.Errorf("parameter %d: %w", i, err)
		}
		// A parameter that is not named with an identifier, such as _ or a pattern, gets a name, as the C export and the binding need to name it.
		name := input.Name
		if !token.IsIdentifier(name) || name == "_" {
			name = fmt.Sprintf("arg%d", i)
		}
		described.Params = append(described.Params, describedParam{Name: name, Type: paramType})
	}
	if output := rustFunc.Sig.Output; output != nil {
		// A Result is the error of the function, and its value the results.
		if output.ResolvedPath != nil && mapper.path(output.ResolvedPath.ID) == "core::result::Result" {
			described.CExport.ReturnsResult = true
			args := output.ResolvedPath.typeArgs()
			if len(args) != 2 {
				return describedFunction{}, errors.New("a Result without its two types is not supported")
			}
			output = &args[0]
		}
		// A tuple is the results, () none.
		resultTypes := []rustdocType{*output}
		if output.Tuple != nil {
			resultTypes = *output.Tuple
		}
		for i, resultType := range resultTypes {
			mapped, err := mapper.resultType(resultType)
			if err != nil {
				return describedFunction{}, fmt.Errorf("result %d: %w", i, err)
			}
			described.Results = append(described.Results, mapped)
		}
	}
	if *described.CExport == (describedFunctionCExport{}) {
		described.CExport = nil
	}
	return described, nil
}

// paramType tells how a parameter of the type paramType goes across, if it can: as it is for a scalar, as a reference or a value for a string, bytes or a handle, and as a callback for impl Fn, FnMut or FnOnce or a reference to dyn Fn or FnMut.
func (mapper *rustMapper) paramType(paramType rustdocType) (describedType, error) {
	if ref := paramType.BorrowedRef; ref != nil {
		refName := "&"
		if ref.IsMutable {
			refName = "&mut"
		}
		inner := ref.Type
		switch {
		case !ref.IsMutable && inner.Primitive != nil && *inner.Primitive == "str":
			return describedType{Kind: describedString, CExport: &describedTypeCExport{Ref: refName}}, nil
		case !ref.IsMutable && inner.Slice != nil && inner.Slice.Primitive != nil && *inner.Slice.Primitive == "u8":
			return describedType{Kind: describedBytes, CExport: &describedTypeCExport{Ref: refName}}, nil
		case inner.ResolvedPath != nil && mapper.handles[inner.ResolvedPath.ID] != "":
			return describedType{Kind: describedHandleOf, Handle: mapper.handles[inner.ResolvedPath.ID], CExport: &describedTypeCExport{Ref: refName}}, nil
		case inner.DynTrait != nil && len(inner.DynTrait.Traits) == 1:
			trait := &inner.DynTrait.Traits[0].Trait
			switch mapper.path(trait.ID) {
			case "core::ops::function::FnMut":
				if !ref.IsMutable {
					return describedType{}, errors.New("&dyn FnMut cannot be called; &mut dyn FnMut can")
				}
			case "core::ops::function::Fn":
			default:
				return describedType{}, fmt.Errorf("the type %s is not supported", mapper.typeString(paramType))
			}
			callback, err := mapper.callback(trait)
			if err != nil {
				return describedType{}, err
			}
			callback.CExport = &describedTypeCExport{Ref: refName}
			return callback, nil
		}
		return describedType{}, fmt.Errorf("the type %s is not supported", mapper.typeString(paramType))
	}
	if len(paramType.ImplTrait) > 0 {
		for _, bound := range paramType.ImplTrait {
			if bound.TraitBound == nil {
				continue
			}
			switch mapper.path(bound.TraitBound.Trait.ID) {
			case "core::ops::function::Fn", "core::ops::function::FnMut", "core::ops::function::FnOnce":
				return mapper.callback(&bound.TraitBound.Trait)
			}
		}
		return describedType{}, fmt.Errorf("the type %s is not supported", mapper.typeString(paramType))
	}
	if paramType.ResolvedPath != nil && mapper.handles[paramType.ResolvedPath.ID] != "" {
		return describedType{}, errors.New("a struct is taken only by reference, as &T or &mut T")
	}
	return mapper.resultType(paramType)
}

// callback describes the closure of the trait Fn, FnMut or FnOnce, whose arguments are of the types that a callback takes, and which returns nothing.
func (mapper *rustMapper) callback(trait *rustdocPathType) (describedType, error) {
	if trait.Args == nil || trait.Args.Parenthesized == nil {
		return describedType{}, errors.New("a closure without its arguments is not supported")
	}
	if output := trait.Args.Parenthesized.Output; output != nil && !(output.Tuple != nil && len(*output.Tuple) == 0) {
		return describedType{}, errors.New("a callback with results is not bound")
	}
	callback := describedType{Kind: describedCallback}
	for i, input := range trait.Args.Parenthesized.Inputs {
		var callbackParam describedType
		switch {
		case input.BorrowedRef != nil && !input.BorrowedRef.IsMutable && input.BorrowedRef.Type.Primitive != nil && *input.BorrowedRef.Type.Primitive == "str":
			callbackParam = describedType{Kind: describedString}
		case input.BorrowedRef != nil && !input.BorrowedRef.IsMutable && input.BorrowedRef.Type.Slice != nil && input.BorrowedRef.Type.Slice.Primitive != nil && *input.BorrowedRef.Type.Slice.Primitive == "u8":
			callbackParam = describedType{Kind: describedBytes}
		case input.Primitive != nil && rustScalars[*input.Primitive].name != "":
			callbackParam = mapper.scalar(*input.Primitive)
		default:
			return describedType{}, fmt.Errorf("callback parameter %d: the type %s is not supported", i, mapper.typeString(input))
		}
		callback.Params = append(callback.Params, callbackParam)
	}
	return callback, nil
}

// scalar describes the primitive type primitive, which is to be one of rustScalars.
func (mapper *rustMapper) scalar(primitive string) describedType {
	scalar := rustScalars[primitive]
	described := describedType{Kind: describedScalar, Scalar: scalar.name}
	if scalar.rustType != "" {
		described.CExport = &describedTypeCExport{RustType: scalar.rustType}
	}
	return described
}

// resultType tells how a result, or a field, of the type resultType goes across, if it can: a scalar, a String, a Vec<u8>, or a struct of the crate as a handle, all owned.
func (mapper *rustMapper) resultType(resultType rustdocType) (describedType, error) {
	switch {
	case resultType.Primitive != nil && rustScalars[*resultType.Primitive].name != "":
		return mapper.scalar(*resultType.Primitive), nil
	case resultType.ResolvedPath != nil:
		pathType := resultType.ResolvedPath
		if handle := mapper.handles[pathType.ID]; handle != "" {
			return describedType{Kind: describedHandleOf, Handle: handle}, nil
		}
		switch mapper.path(pathType.ID) {
		case "alloc::string::String":
			return describedType{Kind: describedString}, nil
		case "alloc::vec::Vec":
			if args := pathType.typeArgs(); len(args) == 1 && args[0].Primitive != nil && *args[0].Primitive == "u8" {
				return describedType{Kind: describedBytes}, nil
			}
		}
	case resultType.BorrowedRef != nil:
		return describedType{}, fmt.Errorf("the type %s, which borrows, is not bound as a result", mapper.typeString(resultType))
	}
	return describedType{}, fmt.Errorf("the type %s is not supported", mapper.typeString(resultType))
}

// typeString writes rustType as Rust does, as far as the warnings need it.
func (mapper *rustMapper) typeString(rustType rustdocType) string {
	switch {
	case rustType.Primitive != nil:
		return *rustType.Primitive
	case rustType.Generic != nil:
		return *rustType.Generic
	case rustType.ResolvedPath != nil:
		pathType := rustType.ResolvedPath
		name := pathType.Path
		if args := pathType.typeArgs(); len(args) > 0 {
			var argStrings []string
			for _, arg := range args {
				argStrings = append(argStrings, mapper.typeString(arg))
			}
			name += "<" + strings.Join(argStrings, ", ") + ">"
		}
		return name
	case rustType.BorrowedRef != nil:
		if rustType.BorrowedRef.IsMutable {
			return "&mut " + mapper.typeString(rustType.BorrowedRef.Type)
		}
		return "&" + mapper.typeString(rustType.BorrowedRef.Type)
	case rustType.Slice != nil:
		return "[" + mapper.typeString(*rustType.Slice) + "]"
	case rustType.Tuple != nil:
		var elems []string
		for _, elem := range *rustType.Tuple {
			elems = append(elems, mapper.typeString(elem))
		}
		return "(" + strings.Join(elems, ", ") + ")"
	case len(rustType.ImplTrait) > 0:
		return "impl Trait"
	case rustType.DynTrait != nil:
		return "dyn Trait"
	}
	return "this type"
}
