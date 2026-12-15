package crossbind

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// The extractor of a callee of Go, which reads the package with Go's own type checker into the model api.

// loadGo reads the package that pattern names from its source and describes what can be bound of it, warning of what cannot. The C functions are prefixed with prefix, the name of the package by default.
func loadGo(pattern, prefix string, warn func(format string, args ...any)) (*calleeDescription, error) {
	config := &packages.Config{Mode: packages.NeedName | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo}
	pkgs, err := packages.Load(config, pattern)
	if err != nil {
		return nil, err
	}
	if packages.PrintErrors(pkgs) > 0 {
		return nil, fmt.Errorf("%s has errors", pattern)
	}
	if len(pkgs) != 1 {
		return nil, fmt.Errorf("%s matches %d packages, not one", pattern, len(pkgs))
	}
	pkg := pkgs[0]
	if prefix == "" {
		prefix = pkg.Name
	}
	// On Windows, the Go runtime refuses a thread whose stack is larger than 64 MiB, on its first call into Go, with the fatal error "bad g0 stack", in runtime.minit.
	pkgAPI := &api{pkgPath: pkg.PkgPath, pkgName: pkg.Name, prefix: prefix, windowsMaxStackSize: 64 << 20}
	docs := collectDocs(pkg)
	// The scope of the package, which holds the objects declared at its top level.
	scope := pkg.Types.Scope()
	// The names of those objects, which Scope.Names returns already sorted, so that the output follows the names rather than the order of the declarations.
	names := scope.Names()

	// The exported struct types of the package, whose values cross to the caller as handles of runtime/cgo, each of which the binding wraps in a type of its own.
	handles := map[*types.TypeName]*handleType{}
	// Look for them among the declared names: of the names of types, skip those unexported, aliases and generic types, which are not bound and are passed over silently, and warn of the rest that are not struct types, such as type Kind int. The struct types left become handle types, before the types of the functions are mapped, so that their parameters and results can refer to them.
	for _, name := range names {
		// Only the names of types; the names of functions, variables and constants are looked at later or not at all.
		typeName, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || !typeName.Exported() || typeName.IsAlias() {
			continue
		}
		// Named because it is not an alias; asserted, rather than assumed, in case go/types names other kinds of types one day. Generic types are skipped, as their type arguments are not known here.
		named, ok := typeName.Type().(*types.Named)
		if !ok || named.TypeParams().Len() > 0 {
			continue
		}
		// What the named type is defined as: only struct types are bound.
		if _, ok := named.Underlying().(*types.Struct); !ok {
			warn("skipping type %s: only struct types are bound", name)
			continue
		}
		handle := &handleType{typeName: typeName, name: name, doc: docs[typeName]}
		handles[typeName] = handle
		pkgAPI.handles = append(pkgAPI.handles, handle)
	}

	// The type mapper tells how each Go type crosses to the caller, now that the handle types are known.
	mapper := &typeMapper{pkg: pkg.Types, handles: handles}
	// The exported functions of the package. Methods are not in the scope of the package, so they are collected with their types below. A function whose signature has a type that is not supported is skipped with a warning.
	for _, name := range names {
		goFunc, ok := scope.Lookup(name).(*types.Func)
		if !ok || !goFunc.Exported() {
			continue
		}
		// nil for the receiver: a function in the scope of the package never has one, as methods belong to their types rather than to the scope.
		boundFunc, err := mapper.mapFunc(goFunc, nil, docs[goFunc])
		if err != nil {
			warn("skipping func %s: %v", name, err)
			continue
		}
		pkgAPI.funcs = append(pkgAPI.funcs, boundFunc)
	}
	// The fields and the methods of each handle type.
	for _, handle := range pkgAPI.handles {
		// Both assertions hold, as the loop above made handle types only of named struct types.
		named := handle.typeName.Type().(*types.Named)
		structType := named.Underlying().(*types.Struct)
		// The exported fields, which are bound as getters. Embedded fields are passed over, as are those of types that are not supported.
		for structField := range structType.Fields() {
			if !structField.Exported() || structField.Embedded() {
				continue
			}
			// A field cannot be a callback, which only a parameter can be.
			fieldType, err := mapper.mapType(structField.Type(), false)
			// A getter of a handle would have to hand out a handle of a value inside another one, which is not done yet.
			if err == nil && fieldType.kind == kindHandle {
				err = errors.New("a field of a struct type is not bound yet")
			}
			if err != nil {
				warn("skipping field %s.%s: %v", handle.name, structField.Name(), err)
				continue
			}
			handle.fields = append(handle.fields, &field{name: structField.Name(), doc: docs[structField], valueType: fieldType})
		}
		// The exported methods. The method set of *T holds the methods of both T and *T, as a handle holds a pointer either way, and the methods promoted from embedded fields too.
		methodSet := types.NewMethodSet(types.NewPointer(named))
		for selection := range methodSet.Methods() {
			goMethod := selection.Obj().(*types.Func)
			if !goMethod.Exported() {
				continue
			}
			boundMethod, err := mapper.mapFunc(goMethod, handle, docs[goMethod])
			if err != nil {
				warn("skipping method %s.%s: %v", handle.name, goMethod.Name(), err)
				continue
			}
			handle.methods = append(handle.methods, boundMethod)
		}
		// In the order of their names, as the functions are.
		sort.Slice(handle.methods, func(i, j int) bool { return handle.methods[i].name < handle.methods[j].name })
	}
	return describe(pkgAPI), nil
}

// collectDocs maps the declared objects of the package to their doc comments.
func collectDocs(pkg *packages.Package) map[types.Object]string {
	docs := map[types.Object]string{}
	// recordDoc records the doc comment of the object that ident declares: the first of groups that is there, as where go/ast puts the comment depends on how the declaration is written.
	recordDoc := func(ident *ast.Ident, groups ...*ast.CommentGroup) {
		for _, group := range groups {
			if group != nil {
				if object := pkg.TypesInfo.Defs[ident]; object != nil {
					docs[object] = strings.TrimSpace(group.Text())
				}
				return
			}
		}
	}
	// The syntax trees of the package, one for each of its files.
	for _, file := range pkg.Syntax {
		// The top-level declarations of the file.
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			// A function, or a method, which has a receiver.
			case *ast.FuncDecl:
				recordDoc(decl.Name, decl.Doc)
			// A generic declaration: one with import, const, var or type, of one spec or of several in parentheses; only the type specs are of interest. The doc comment of an unparenthesized type declaration goes to the GenDecl, not to its TypeSpec, so both are tried.
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					typeSpec, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					// The doc comment of the type, whatever kind of type it is.
					recordDoc(typeSpec.Name, typeSpec.Doc, decl.Doc)
					structType, ok := typeSpec.Type.(*ast.StructType)
					if !ok {
						continue
					}
					// The doc comments of the fields of a struct type: the comment above a field, or else the one at the end of its line. A field of several names, such as X, Y int, gives its comment to each of them, and an embedded field, which has no names, is passed over.
					for _, astField := range structType.Fields.List {
						for _, name := range astField.Names {
							recordDoc(name, astField.Doc, astField.Comment)
						}
					}
				}
			}
		}
	}
	return docs
}

// typeMapper maps the Go types of the package to how they cross to the caller, valueType, and the functions and methods whose types all cross to what is bound of them.
type typeMapper struct {
	// pkg is the package, against which the names of types in warnings are written.
	pkg     *types.Package
	handles map[*types.TypeName]*handleType
}

// errorType is the predeclared type error, which a last result may be.
var errorType = types.Universe.Lookup("error").Type()

// mapFunc maps the Go function or method goFunc, of the handle type receiver if it is a method, to the function that is bound of it, if all the types of its signature can go across.
func (mapper *typeMapper) mapFunc(goFunc *types.Func, receiver *handleType, doc string) (*function, error) {
	signature := goFunc.Signature()
	if signature.TypeParams().Len() > 0 || signature.RecvTypeParams().Len() > 0 {
		return nil, errors.New("generic functions are not bound")
	}
	if signature.Variadic() {
		return nil, errors.New("variadic functions are not bound")
	}
	boundFunc := &function{name: goFunc.Name(), doc: doc, receiver: receiver}
	for i := range signature.Params().Len() {
		goParam := signature.Params().At(i)
		// A parameter may be a callback.
		paramType, err := mapper.mapType(goParam.Type(), true)
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i, err)
		}
		// A parameter without a name, or with the blank one, gets one, as the C export and the binding need to name it.
		name := goParam.Name()
		if name == "" || name == "_" {
			name = fmt.Sprintf("arg%d", i)
		}
		boundFunc.params = append(boundFunc.params, param{name: name, valueType: paramType})
	}
	goResults := signature.Results()
	for i := range goResults.Len() {
		goResultType := goResults.At(i).Type()
		if types.Identical(goResultType, errorType) {
			if i != goResults.Len()-1 {
				return nil, errors.New("an error is bound only as the last result")
			}
			boundFunc.returnsError = true
			continue
		}
		resultType, err := mapper.mapType(goResultType, false)
		if err != nil {
			return nil, fmt.Errorf("result %d: %w", i, err)
		}
		boundFunc.results = append(boundFunc.results, resultType)
	}
	return boundFunc, nil
}

// mapType tells how goType goes across, if it can. callbackOK tells whether it may be a function, which only a parameter may be.
func (mapper *typeMapper) mapType(goType types.Type, callbackOK bool) (valueType, error) {
	goType = types.Unalias(goType)
	switch goType := goType.(type) {
	case *types.Basic:
		if goType.Kind() == types.String {
			return valueType{kind: kindString}, nil
		}
		if scalarTypes, ok := scalars[goType.Kind()]; ok {
			return valueType{kind: kindScalar, scalar: scalarTypes}, nil
		}
	case *types.Slice:
		// Only []byte, of the slices.
		if elemType, ok := types.Unalias(goType.Elem()).(*types.Basic); ok && elemType.Kind() == types.Uint8 {
			return valueType{kind: kindBytes}, nil
		}
	case *types.Named:
		if handle, ok := mapper.handles[goType.Obj()]; ok {
			return valueType{kind: kindHandle, handle: handle}, nil
		}
	case *types.Pointer:
		if named, ok := types.Unalias(goType.Elem()).(*types.Named); ok {
			if handle, ok := mapper.handles[named.Obj()]; ok {
				return valueType{kind: kindHandle, handle: handle, pointer: true}, nil
			}
		}
	case *types.Signature:
		if !callbackOK {
			return valueType{}, errors.New("a function is bound only as a parameter")
		}
		if goType.Results().Len() > 0 || goType.Variadic() {
			return valueType{}, errors.New("a callback with results or variadic is not bound")
		}
		callback := valueType{kind: kindCallback}
		for i := range goType.Params().Len() {
			// A callback does not take a callback.
			callbackParam, err := mapper.mapType(goType.Params().At(i).Type(), false)
			if err != nil {
				return valueType{}, fmt.Errorf("callback parameter %d: %w", i, err)
			}
			if callbackParam.kind == kindHandle {
				return valueType{}, errors.New("a handle is not passed to a callback yet")
			}
			callback.callbackParams = append(callback.callbackParams, callbackParam)
		}
		return callback, nil
	}
	return valueType{}, fmt.Errorf("the type %s is not supported", types.TypeString(goType, types.RelativeTo(mapper.pkg)))
}
