package analyse

// NewFallbackSymbolResolver wraps primary with a fallback SymbolResolver while
// preserving primary's allocation-light internal view hooks (method, function,
// parameter reference, and declared-method iteration views).
func NewFallbackSymbolResolver(primary, fallback SymbolResolver) SymbolResolver {
	if isNilSymbolResolver(primary) {
		return fallback
	}
	if isNilSymbolResolver(fallback) {
		return primary
	}
	return fallbackSymbolResolver{primary: primary, fallback: fallback}
}

func isNilSymbolResolver(r SymbolResolver) bool {
	if r == nil {
		return true
	}
	switch v := r.(type) {
	case *ProjectIndex:
		return v == nil
	case *SemanticSnapshot:
		return v == nil
	}
	return false
}

type fallbackSymbolResolver struct {
	primary  SymbolResolver
	fallback SymbolResolver
}

func (r fallbackSymbolResolver) ResolveServiceType(id string) (string, bool) {
	if sr, ok := r.primary.(interface{ ResolveServiceType(string) (string, bool) }); ok {
		if typ, found := sr.ResolveServiceType(id); found {
			return typ, true
		}
	}
	if sr, ok := r.fallback.(interface{ ResolveServiceType(string) (string, bool) }); ok {
		return sr.ResolveServiceType(id)
	}
	return "", false
}

func (r fallbackSymbolResolver) ClassExists(name string) bool {
	if r.primary.ClassExists(name) {
		return true
	}
	return r.fallback.ClassExists(name)
}

func (r fallbackSymbolResolver) FunctionExists(name string) bool {
	if r.primary.FunctionExists(name) {
		return true
	}
	return r.fallback.FunctionExists(name)
}

func (r fallbackSymbolResolver) ConstantExists(name string) bool {
	if r.primary.ConstantExists(name) {
		return true
	}
	return r.fallback.ConstantExists(name)
}

func (r fallbackSymbolResolver) ResolveClass(name string) (ResolvedClass, bool) {
	if class, ok := r.primary.ResolveClass(name); ok {
		return class, true
	}
	return r.fallback.ResolveClass(name)
}

func (r fallbackSymbolResolver) ResolveMethod(className, methodName string) (ResolvedMethod, bool) {
	if method, ok := r.primary.ResolveMethod(className, methodName); ok {
		return method, true
	}
	return r.fallback.ResolveMethod(className, methodName)
}

func (r fallbackSymbolResolver) ResolveMethodWithGenerics(className, methodName string, typeArguments []string) (ResolvedMethod, bool) {
	if method, ok := resolveMethodWithGenerics(r.primary, className, methodName, typeArguments); ok {
		return method, true
	}
	return resolveMethodWithGenerics(r.fallback, className, methodName, typeArguments)
}

func (r fallbackSymbolResolver) ResolveOwnMethod(className, methodName string) (ResolvedMethod, bool) {
	if method, ok := r.primary.ResolveOwnMethod(className, methodName); ok {
		return method, true
	}
	return r.fallback.ResolveOwnMethod(className, methodName)
}

func (r fallbackSymbolResolver) MethodsDeclaredBy(className string) []ResolvedMethod {
	if methods := r.primary.MethodsDeclaredBy(className); len(methods) > 0 {
		return methods
	}
	return r.fallback.MethodsDeclaredBy(className)
}

func (r fallbackSymbolResolver) ResolveProperty(className, propertyName string) (ResolvedProperty, bool) {
	if prop, ok := r.primary.ResolveProperty(className, propertyName); ok {
		return prop, true
	}
	return r.fallback.ResolveProperty(className, propertyName)
}

func (r fallbackSymbolResolver) ResolveConstant(className, constantName string) (ResolvedConstant, bool) {
	if c, ok := r.primary.ResolveConstant(className, constantName); ok {
		return c, true
	}
	return r.fallback.ResolveConstant(className, constantName)
}

func (r fallbackSymbolResolver) ResolveOwnConstant(className, constantName string) (ResolvedConstant, bool) {
	if c, ok := r.primary.ResolveOwnConstant(className, constantName); ok {
		return c, true
	}
	return r.fallback.ResolveOwnConstant(className, constantName)
}

func (r fallbackSymbolResolver) ResolveFunction(name string) (ResolvedFunction, bool) {
	if fn, ok := r.primary.ResolveFunction(name); ok {
		return fn, true
	}
	return r.fallback.ResolveFunction(name)
}

func (r fallbackSymbolResolver) DuplicateClasses(filename string) []DuplicateSymbol {
	return r.primary.DuplicateClasses(filename)
}

func (r fallbackSymbolResolver) resolveMethodView(className, methodName string) (ResolvedMethod, bool) {
	if method, ok := resolveMethodView(r.primary, className, methodName); ok {
		return method, true
	}
	return resolveMethodView(r.fallback, className, methodName)
}

func (r fallbackSymbolResolver) resolveOwnMethodView(className, methodName string) (ResolvedMethod, bool) {
	if method, ok := resolveOwnMethodView(r.primary, className, methodName); ok {
		return method, true
	}
	return resolveOwnMethodView(r.fallback, className, methodName)
}

func (r fallbackSymbolResolver) resolveFunctionView(name string) (ResolvedFunction, bool) {
	if fn, ok := resolveFunctionView(r.primary, name); ok {
		return fn, true
	}
	return resolveFunctionView(r.fallback, name)
}

func (r fallbackSymbolResolver) methodReferenceParams(className, methodName string) ([]ResolvedParam, bool) {
	if params, ok := resolveMethodReferenceParams(r.primary, className, methodName); ok {
		return params, true
	}
	return resolveMethodReferenceParams(r.fallback, className, methodName)
}

func (r fallbackSymbolResolver) rangeMethodsDeclaredBy(className string, visit func(ResolvedMethod) bool) {
	found := false
	rangeMethodsDeclaredBy(r.primary, className, func(method ResolvedMethod) bool {
		found = true
		return visit(method)
	})
	if found {
		return
	}
	rangeMethodsDeclaredBy(r.fallback, className, visit)
}
