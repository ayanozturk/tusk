package analyse

import (
	"strings"
)

func (idx *ProjectIndex) ClassExists(name string) bool {
	_, ok := idx.ResolveClass(name)
	return ok
}

func (idx *ProjectIndex) FunctionExists(name string) bool {
	_, ok := idx.ResolveFunction(name)
	return ok
}

// lookupLowerKey performs a case-insensitive map lookup for a PHP symbol name
// (trimming any leading backslash and ASCII-lowercasing into a stack buffer)
// without heap allocations for identifiers up to 128 bytes.
func lookupLowerKey[V any](m map[string]V, name string) (V, bool) {
	if len(m) == 0 {
		var zero V
		return zero, false
	}
	s := strings.TrimPrefix(name, "\\")
	firstUpper, hasNonASCII := scanASCIIUpper(s)
	if hasNonASCII {
		v, ok := m[strings.ToLower(s)]
		return v, ok
	}
	if firstUpper < 0 {
		v, ok := m[s]
		return v, ok
	}
	if len(s) <= 128 {
		return lookupLowerKeyStack(m, s, firstUpper)
	}
	v, ok := m[asciiLowerIdent(s)]
	return v, ok
}

func scanASCIIUpper(s string) (firstUpper int, hasNonASCII bool) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return -1, true
		}
		if c >= 'A' && c <= 'Z' {
			return i, false
		}
	}
	return -1, false
}

func lookupLowerKeyStack[V any](m map[string]V, s string, firstUpper int) (V, bool) {
	var buf [128]byte
	copy(buf[:firstUpper], s[:firstUpper])
	for i := firstUpper; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			v, ok := m[strings.ToLower(s)]
			return v, ok
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	v, ok := m[string(buf[:len(s)])]
	return v, ok
}

func (idx *ProjectIndex) ConstantExists(name string) bool {
	if _, ok := lookupLowerKey(idx.Constants, name); ok {
		return true
	}
	if className, constName, ok := strings.Cut(name, "::"); ok {
		_, ok := idx.ResolveConstant(className, constName)
		return ok
	}
	return false
}

func (idx *ProjectIndex) ResolveClass(name string) (ResolvedClass, bool) {
	if class, ok := lookupLowerKey(idx.Classes, name); ok {
		return class, true
	}
	key := indexKey(name)
	if short := unqualifiedName(key); short != key && isBuiltinClassName(short) {
		class, ok := idx.Classes[short]
		return class, ok
	}
	if class, ok := idx.resolveKnownClassSuffix(key); ok {
		return class, true
	}
	return ResolvedClass{}, false
}

func (idx *ProjectIndex) ResolveMethod(className, methodName string) (ResolvedMethod, bool) {
	if method, found, safe := idx.resolveMethodFromNonGenericLineage(className, methodName); safe {
		if !found {
			return ResolvedMethod{}, false
		}
		// Public callers may mutate the returned parameter metadata. Keep the
		// allocation-light traversal internal, then detach only the mutable slice.
		method = cloneResolvedMethod(method)
		return method, true
	}
	return idx.resolveMethodWithTemplates(className, methodName, nil, make(map[string]struct{}))
}

func (idx *ProjectIndex) resolveMethodFromNonGenericLineage(className, methodName string) (ResolvedMethod, bool, bool) {
	if idx == nil || idx.classLineages == nil {
		return ResolvedMethod{}, false, false
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false, true
	}
	lineage, ok := lookupLowerKey(idx.classLineages, class.Name)
	if !ok {
		return ResolvedMethod{}, false, false
	}
	for _, candidate := range lineage {
		resolved, ok := lookupLowerKey(idx.Classes, candidate)
		if !ok || len(resolved.GenericParents) != 0 {
			return ResolvedMethod{}, false, false
		}
		if methods, ok := lookupLowerKey(idx.Methods, candidate); ok {
			if method, found := lookupLowerKey(methods, methodName); found {
				method.DeclaringClass = resolved.Name
				return method, true, true
			}
		}
	}
	return ResolvedMethod{}, false, true
}

// ResolveMethodWithGenerics resolves a method on a generic class instance.
// className is the fully qualified class name (e.g., "Repository").
// typeArguments are the generic type arguments (e.g., ["User"] for Repository<User>).
func (idx *ProjectIndex) ResolveMethodWithGenerics(className, methodName string, typeArguments []string) (ResolvedMethod, bool) {
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false
	}
	if len(class.TemplateParams) == 0 {
		if len(typeArguments) == 0 {
			return idx.ResolveMethod(className, methodName)
		}
		bindings := templateBindingsFromAncestors(idx, className, typeArguments)
		if len(bindings) == 0 {
			return idx.ResolveMethod(className, methodName)
		}
		return idx.resolveMethodWithTemplates(className, methodName, bindings, make(map[string]struct{}))
	}
	if len(typeArguments) == 0 {
		return idx.ResolveMethod(className, methodName)
	}

	// Build bindings: T -> User, K -> string, etc.
	bindings := make(map[string]string, len(class.TemplateParams))
	for i, param := range class.TemplateParams {
		if i < len(typeArguments) {
			bindings[param] = typeArguments[i]
		}
	}

	return idx.resolveMethodWithTemplates(className, methodName, bindings, make(map[string]struct{}))
}

func templateBindingsFromAncestors(idx *ProjectIndex, className string, typeArguments []string) map[string]string {
	if idx == nil || className == "" || len(typeArguments) == 0 {
		return nil
	}
	for _, candidate := range idx.classLineage(className) {
		class, ok := idx.ResolveClass(candidate)
		if !ok || len(class.TemplateParams) == 0 {
			continue
		}
		bindings := make(map[string]string, len(class.TemplateParams))
		for i, param := range class.TemplateParams {
			if i < len(typeArguments) {
				bindings[param] = typeArguments[i]
			}
		}
		if len(bindings) > 0 {
			return bindings
		}
	}
	return nil
}

func (idx *ProjectIndex) methodReferenceParams(className, methodName string) ([]ResolvedParam, bool) {
	var seen [32]string
	return idx.methodReferenceParamsSeen(className, methodName, seen[:0])
}

func (idx *ProjectIndex) methodReferenceParamsSeen(className, methodName string, seen []string) ([]ResolvedParam, bool) {
	if idx == nil {
		return nil, false
	}
	if len(seen) == cap(seen) {
		method, ok := idx.resolveMethodView(className, methodName)
		return method.Params, ok
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return nil, false
	}
	key := indexKey(class.Name)
	for _, visited := range seen {
		if visited == key {
			return nil, false
		}
	}
	seen = append(seen, key)
	if method, found := idx.Methods[key][asciiLowerIdent(methodName)]; found {
		return method.Params, true
	}
	for _, parentName := range class.Traits {
		if params, found := idx.methodReferenceParamsSeen(parentName, methodName, seen); found {
			return params, true
		}
	}
	for _, parentName := range class.Extends {
		if params, found := idx.methodReferenceParamsSeen(parentName, methodName, seen); found {
			return params, true
		}
	}
	for _, parentName := range class.Implements {
		if params, found := idx.methodReferenceParamsSeen(parentName, methodName, seen); found {
			return params, true
		}
	}
	return nil, false
}

func (idx *ProjectIndex) ResolveOwnMethod(className, methodName string) (ResolvedMethod, bool) {
	method, ok := idx.resolveOwnMethodView(className, methodName)
	if !ok {
		return ResolvedMethod{}, false
	}
	method = cloneResolvedMethod(method)
	return method, true
}

func cloneResolvedMethod(method ResolvedMethod) ResolvedMethod {
	method.Params = append([]ResolvedParam(nil), method.Params...)
	method.TemplateParams = append([]string(nil), method.TemplateParams...)
	method.TemplateBounds = append([]string(nil), method.TemplateBounds...)
	return method
}

func (idx *ProjectIndex) resolveOwnMethodView(className, methodName string) (ResolvedMethod, bool) {
	if idx == nil {
		return ResolvedMethod{}, false
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false
	}
	methods, ok := lookupLowerKey(idx.Methods, class.Name)
	if !ok {
		return ResolvedMethod{}, false
	}
	method, ok := lookupLowerKey(methods, methodName)
	if !ok {
		return ResolvedMethod{}, false
	}
	method.DeclaringClass = class.Name
	return method, true
}

func (idx *ProjectIndex) resolveMethodView(className, methodName string) (ResolvedMethod, bool) {
	if idx == nil {
		return ResolvedMethod{}, false
	}
	var seen [32]string
	return idx.resolveMethodViewSeen(className, asciiLowerIdent(methodName), seen[:0])
}

func (idx *ProjectIndex) resolveMethodViewSeen(className, lowerMethodName string, seen []string) (ResolvedMethod, bool) {
	if len(seen) == cap(seen) {
		visited := make(map[string]struct{}, len(seen)+8)
		for _, key := range seen {
			visited[key] = struct{}{}
		}
		return idx.resolveMethodViewMapped(className, lowerMethodName, visited)
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false
	}
	key := indexKey(class.Name)
	for _, visited := range seen {
		if visited == key {
			return ResolvedMethod{}, false
		}
	}
	seen = append(seen, key)
	if method, found := idx.Methods[key][lowerMethodName]; found {
		method.DeclaringClass = class.Name
		return method, true
	}
	for _, parentName := range class.Traits {
		if method, found := idx.resolveMethodViewSeen(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	for _, parentName := range class.Extends {
		if method, found := idx.resolveMethodViewSeen(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	for _, parentName := range class.Implements {
		if method, found := idx.resolveMethodViewSeen(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	return ResolvedMethod{}, false
}

func (idx *ProjectIndex) resolveMethodViewMapped(className, lowerMethodName string, seen map[string]struct{}) (ResolvedMethod, bool) {
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false
	}
	key := indexKey(class.Name)
	if _, exists := seen[key]; exists {
		return ResolvedMethod{}, false
	}
	seen[key] = struct{}{}
	if method, found := idx.Methods[key][lowerMethodName]; found {
		method.DeclaringClass = class.Name
		return method, true
	}
	for _, parentName := range class.Traits {
		if method, found := idx.resolveMethodViewMapped(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	for _, parentName := range class.Extends {
		if method, found := idx.resolveMethodViewMapped(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	for _, parentName := range class.Implements {
		if method, found := idx.resolveMethodViewMapped(parentName, lowerMethodName, seen); found {
			return method, true
		}
	}
	return ResolvedMethod{}, false
}

func (idx *ProjectIndex) MethodsDeclaredBy(className string) []ResolvedMethod {
	if idx == nil {
		return nil
	}
	methods := idx.methodsDeclaredView(className)
	result := make([]ResolvedMethod, len(methods))
	for i := range methods {
		result[i] = cloneResolvedMethod(methods[i])
	}
	return result
}

func (idx *ProjectIndex) rangeMethodsDeclaredBy(className string, visit func(ResolvedMethod) bool) {
	if idx == nil || visit == nil {
		return
	}
	for _, method := range idx.methodsDeclaredView(className) {
		if !visit(method) {
			return
		}
	}
}

func (idx *ProjectIndex) methodsDeclaredView(className string) []ResolvedMethod {
	if idx == nil {
		return nil
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return nil
	}
	if idx.methodsDeclared != nil {
		methods, _ := lookupLowerKey(idx.methodsDeclared, class.Name)
		return methods
	}
	// Mutable indexes constructed directly retain compatibility. Immutable
	// indexes returned by BuildProjectIndex always use the precomputed path.
	return buildMethodsDeclaredView(idx, indexKey(class.Name), class.Name)
}

func (idx *ProjectIndex) resolveMethodWithTemplates(className, methodName string, bindings map[string]string, seen map[string]struct{}) (ResolvedMethod, bool) {
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedMethod{}, false
	}
	key := indexKey(class.Name)
	if _, exists := seen[key]; exists {
		return ResolvedMethod{}, false
	}
	seen[key] = struct{}{}
	defer delete(seen, key)
	if method, found := idx.Methods[key][asciiLowerIdent(methodName)]; found {
		// ResolvedMethod is returned by value, but Params is a slice. Clone it
		// before applying call-specific generic bindings so resolution cannot
		// mutate the project index or race with concurrent snapshot readers.
		method = cloneResolvedMethod(method)
		method.DeclaringClass = class.Name
		method.ReturnType = ApplyTemplateBindings(method.ReturnType, bindings)
		method.NativeReturnType = ApplyTemplateBindings(method.NativeReturnType, bindings)
		for i := range method.Params {
			method.Params[i].Type = ApplyTemplateBindings(method.Params[i].Type, bindings)
			method.Params[i].CallableReturnType = ApplyTemplateBindings(method.Params[i].CallableReturnType, bindings)
			method.Params[i].CallableSignature = ApplyTemplateBindings(method.Params[i].CallableSignature, bindings)
		}
		for i := range method.TemplateBounds {
			method.TemplateBounds[i] = ApplyTemplateBindings(method.TemplateBounds[i], bindings)
		}
		// An override without its own PHPDoc keeps the inherited PHPDoc
		// contract when both native signatures are the same. This is how a
		// generic proxy can redeclare `object|null` while its parent refines the
		// result to `T|null`.
		if sameResolvedType(method.ReturnType, method.NativeReturnType) {
			if inherited, inheritedFound := idx.resolveInheritedMethodWithTemplates(class, methodName, bindings, seen); inheritedFound &&
				!sameResolvedType(inherited.ReturnType, inherited.NativeReturnType) &&
				sameResolvedType(method.NativeReturnType, inherited.NativeReturnType) {
				method.ReturnType = inherited.ReturnType
			}
		}
		return method, true
	}
	return idx.resolveInheritedMethodWithTemplates(class, methodName, bindings, seen)
}

func (idx *ProjectIndex) resolveInheritedMethodWithTemplates(class ResolvedClass, methodName string, bindings map[string]string, seen map[string]struct{}) (ResolvedMethod, bool) {
	parents := append(append(append([]string(nil), class.Traits...), class.Extends...), class.Implements...)
	for _, parentName := range parents {
		parent, parentOK := idx.ResolveClass(parentName)
		if !parentOK {
			continue
		}
		parentBindings := map[string]string(nil)
		if relation, relationOK := genericRelationTo(class, parentName); relationOK {
			parentBindings = bindGenericParent(parent, relation, bindings)
		} else if len(bindings) > 0 {
			parentBindings = bindings
		}
		if method, found := idx.resolveMethodWithTemplates(parent.Name, methodName, parentBindings, seen); found {
			return method, true
		}
	}
	return ResolvedMethod{}, false
}

func sameResolvedType(left, right string) bool {
	leftType := ParseType(left)
	rightType := ParseType(right)
	return !leftType.IsEmpty() && !rightType.IsEmpty() && leftType.dnfString() == rightType.dnfString()
}

func (idx *ProjectIndex) ResolveProperty(className, propertyName string) (ResolvedProperty, bool) {
	trimmedProp := strings.TrimPrefix(propertyName, "$")
	for _, candidate := range idx.classLineage(className) {
		properties, ok := lookupLowerKey(idx.Properties, candidate)
		if !ok || properties == nil {
			continue
		}
		if property, ok := lookupLowerKey(properties, trimmedProp); ok {
			return property, true
		}
	}
	return ResolvedProperty{}, false
}

func (idx *ProjectIndex) ResolveConstant(className, constantName string) (ResolvedConstant, bool) {
	for _, candidate := range idx.classLineage(className) {
		constants, ok := lookupLowerKey(idx.ClassConsts, candidate)
		if !ok || constants == nil {
			continue
		}
		if constant, ok := lookupLowerKey(constants, constantName); ok {
			constant.DeclaringClass = candidate
			return constant, true
		}
	}
	return ResolvedConstant{}, false
}

func (idx *ProjectIndex) ResolveOwnConstant(className, constantName string) (ResolvedConstant, bool) {
	if idx == nil {
		return ResolvedConstant{}, false
	}
	class, ok := idx.ResolveClass(className)
	if !ok {
		return ResolvedConstant{}, false
	}
	constants, ok := lookupLowerKey(idx.ClassConsts, class.Name)
	if !ok {
		return ResolvedConstant{}, false
	}
	constant, ok := lookupLowerKey(constants, constantName)
	if !ok {
		return ResolvedConstant{}, false
	}
	constant.DeclaringClass = class.Name
	return constant, true
}

func (idx *ProjectIndex) DuplicateClasses(filename string) []DuplicateSymbol {
	if idx == nil {
		return nil
	}
	duplicates := make([]DuplicateSymbol, 0)
	for _, duplicate := range idx.Duplicates {
		if filename == "" || duplicate.File == filename {
			duplicates = append(duplicates, duplicate)
		}
	}
	return duplicates
}

func (idx *ProjectIndex) ResolveFunction(name string) (ResolvedFunction, bool) {
	return lookupLowerKey(idx.Functions, name)
}

func (idx *ProjectIndex) resolveFunctionView(name string) (ResolvedFunction, bool) {
	return idx.ResolveFunction(name)
}

func (idx *ProjectIndex) classLineage(className string) []string {
	if idx == nil {
		return nil
	}
	lookupName := className
	if class, ok := idx.ResolveClass(className); ok {
		lookupName = class.Name
	}
	if lineage, ok := lookupLowerKey(idx.classLineages, lookupName); ok {
		return lineage
	}
	// Mutable indexes constructed directly retain compatibility. Immutable
	// indexes returned by BuildProjectIndex always use the precomputed path.
	return buildClassLineage(idx, className)
}

func buildClassLineageViews(idx *ProjectIndex) map[string][]string {
	views := make(map[string][]string, len(idx.Classes))
	for key, class := range idx.Classes {
		views[key] = buildClassLineage(idx, class.Name)
	}
	return views
}

func buildClassLineage(idx *ProjectIndex, className string) []string {
	var out []string
	seen := map[string]struct{}{}
	var walk func(string)
	walk = func(name string) {
		key := indexKey(name)
		if key == "" {
			return
		}
		class, ok := idx.ResolveClass(name)
		if ok {
			key = indexKey(class.Name)
			name = class.Name
		}
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, name)
		if !ok {
			return
		}
		for _, trait := range class.Traits {
			walk(trait)
		}
		for _, parent := range class.Extends {
			walk(parent)
		}
		for _, iface := range class.Implements {
			walk(iface)
		}
	}
	walk(className)
	return out
}

func (idx *ProjectIndex) resolveKnownClassSuffix(key string) (ResolvedClass, bool) {
	s := strings.TrimPrefix(key, `\`)
	for {
		sep := strings.IndexByte(s, '\\')
		if sep < 0 {
			return ResolvedClass{}, false
		}
		s = s[sep+1:]
		if strings.IndexByte(s, '\\') < 0 {
			return ResolvedClass{}, false
		}
		if class, ok := idx.Classes[s]; ok {
			return class, true
		}
	}
}
