package analyse

import (
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

type stubFallbackResolver struct {
	serviceTypes map[string]string
	classes      map[string]ResolvedClass
	methods      map[string]ResolvedMethod
	functions    map[string]ResolvedFunction
}

func (s stubFallbackResolver) ResolveServiceType(id string) (string, bool) {
	v, ok := s.serviceTypes[id]
	return v, ok
}
func (s stubFallbackResolver) ClassExists(name string) bool    { _, ok := s.classes[name]; return ok }
func (s stubFallbackResolver) FunctionExists(name string) bool { _, ok := s.functions[name]; return ok }
func (s stubFallbackResolver) ConstantExists(name string) bool { return false }
func (s stubFallbackResolver) ResolveClass(name string) (ResolvedClass, bool) {
	c, ok := s.classes[name]
	return c, ok
}
func (s stubFallbackResolver) ResolveMethod(className, methodName string) (ResolvedMethod, bool) {
	m, ok := s.methods[className+"::"+methodName]
	return m, ok
}
func (s stubFallbackResolver) ResolveOwnMethod(className, methodName string) (ResolvedMethod, bool) {
	return s.ResolveMethod(className, methodName)
}
func (s stubFallbackResolver) MethodsDeclaredBy(className string) []ResolvedMethod { return nil }
func (s stubFallbackResolver) ResolveProperty(className, propertyName string) (ResolvedProperty, bool) {
	return ResolvedProperty{}, false
}
func (s stubFallbackResolver) ResolveConstant(className, constantName string) (ResolvedConstant, bool) {
	return ResolvedConstant{}, false
}
func (s stubFallbackResolver) ResolveOwnConstant(className, constantName string) (ResolvedConstant, bool) {
	return ResolvedConstant{}, false
}
func (s stubFallbackResolver) ResolveFunction(name string) (ResolvedFunction, bool) {
	fn, ok := s.functions[name]
	return fn, ok
}
func (s stubFallbackResolver) DuplicateClasses(filename string) []DuplicateSymbol { return nil }

func TestNewFallbackSymbolResolverPreservesViewHooks(t *testing.T) {
	src := []byte(`<?php
class PrimaryClass {
	public function greet(string &$name): string { return $name; }
}
function primary_fn(int $x): int { return $x; }
`)
	nodes, _ := syntax.ParseAST(src)
	project := BuildProjectIndex(map[string][]ast.Node{"primary.php": nodes})

	fallback := &stubFallbackResolver{
		serviceTypes: map[string]string{"svc.mailer": `App\Mailer`},
		classes:      map[string]ResolvedClass{"FallbackClass": {Name: "FallbackClass", Kind: "class"}},
		methods: map[string]ResolvedMethod{
			"FallbackClass::run": {Name: "run", DeclaringClass: "FallbackClass", ReturnType: "void"},
		},
		functions: map[string]ResolvedFunction{
			"fallback_fn": {Name: "fallback_fn", ReturnType: "bool"},
		},
	}

	resolver := NewFallbackSymbolResolver(project, fallback)

	assertFallbackResolverViewHooks(t, resolver)
	assertFallbackPrimaryLookups(t, resolver)
	assertFallbackSecondaryLookups(t, resolver)

	// Zero-allocation check for resolveMethodView on primary hit.
	allocs := testing.AllocsPerRun(100, func() {
		m, ok := resolveMethodView(resolver, "PrimaryClass", "greet")
		if !ok || m.Name != "greet" {
			t.Fatalf("unexpected miss")
		}
	})
	if allocs > 0 {
		t.Fatalf("resolveMethodView via NewFallbackSymbolResolver allocated %.1f allocs/op, want 0", allocs)
	}

	// Nil primary/fallback return the non-nil counterpart directly.
	var nilProject *ProjectIndex
	if NewFallbackSymbolResolver(nilProject, fallback) != fallback {
		t.Fatalf("expected nil primary to return fallback directly")
	}
	if NewFallbackSymbolResolver(project, nil) != project {
		t.Fatalf("expected nil fallback to return primary directly")
	}
}

func assertFallbackResolverViewHooks(t *testing.T, resolver SymbolResolver) {
	t.Helper()
	// Verify internal view hooks are preserved on the wrapped resolver.
	if _, ok := resolver.(methodViewResolver); !ok {
		t.Fatalf("expected wrapped resolver to implement methodViewResolver")
	}
	if _, ok := resolver.(functionViewResolver); !ok {
		t.Fatalf("expected wrapped resolver to implement functionViewResolver")
	}
	if _, ok := resolver.(methodReferenceParamResolver); !ok {
		t.Fatalf("expected wrapped resolver to implement methodReferenceParamResolver")
	}
	if _, ok := resolver.(methodsDeclaredRanger); !ok {
		t.Fatalf("expected wrapped resolver to implement methodsDeclaredRanger")
	}
}

func assertFallbackPrimaryLookups(t *testing.T, resolver SymbolResolver) {
	t.Helper()
	// Primary lookups succeed via view hooks.
	if m, ok := resolveMethodView(resolver, "PrimaryClass", "greet"); !ok || m.Name != "greet" {
		t.Fatalf("resolveMethodView primary = (%+v, %v), want greet", m, ok)
	}
	if m, ok := resolveOwnMethodView(resolver, "PrimaryClass", "greet"); !ok || m.Name != "greet" {
		t.Fatalf("resolveOwnMethodView primary = (%+v, %v), want greet", m, ok)
	}
	if fn, ok := resolveFunctionView(resolver, "primary_fn"); !ok || fn.Name != "primary_fn" {
		t.Fatalf("resolveFunctionView primary = (%+v, %v), want primary_fn", fn, ok)
	}
	if params, ok := resolveMethodReferenceParams(resolver, "PrimaryClass", "greet"); !ok || len(params) != 1 || !params[0].IsByRef {
		t.Fatalf("resolveMethodReferenceParams primary = (%+v, %v), want 1 by-ref param", params, ok)
	}
}

func assertFallbackSecondaryLookups(t *testing.T, resolver SymbolResolver) {
	t.Helper()
	// Fallback lookups succeed when primary misses.
	if m, ok := resolveMethodView(resolver, "FallbackClass", "run"); !ok || m.Name != "run" {
		t.Fatalf("resolveMethodView fallback = (%+v, %v), want run", m, ok)
	}
	if fn, ok := resolveFunctionView(resolver, "fallback_fn"); !ok || fn.Name != "fallback_fn" {
		t.Fatalf("resolveFunctionView fallback = (%+v, %v), want fallback_fn", fn, ok)
	}
	if sr, ok := resolver.(interface{ ResolveServiceType(string) (string, bool) }); !ok {
		t.Fatalf("expected ResolveServiceType delegation")
	} else if svc, found := sr.ResolveServiceType("svc.mailer"); !found || svc != `App\Mailer` {
		t.Fatalf("ResolveServiceType = (%q, %v), want App\\Mailer", svc, found)
	}
}
