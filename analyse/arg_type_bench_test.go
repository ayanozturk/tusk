package analyse

import (
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func BenchmarkPositionalArgumentTypes(b *testing.B) {
	method := ResolvedMethod{
		Name: "accept",
		Params: []ResolvedParam{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"},
			{Name: "c", Type: "int"}, {Name: "d", Type: "int"},
			{Name: "e", Type: "int"}, {Name: "f", Type: "int"},
			{Name: "g", Type: "int"}, {Name: "h", Type: "int"},
			{Name: "i", Type: "int"}, {Name: "j", Type: "int"},
		},
	}
	args := make([]ast.Node, len(method.Params))
	for i := range args {
		args[i] = &ast.IntegerLiteral{Value: int64(i)}
	}
	b.ReportAllocs()
	for b.Loop() {
		var issues []AnalysisIssue
		checkResolvedCallArgTypes("Function accept", method, args, nil, nil, "test.php", &issues, "")
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	}
}

// Benchmark the type-checking portion of calls with no supplied arguments.
// Argument-count diagnostics are handled separately by the traversal.
func BenchmarkZeroArgumentCallTypes(b *testing.B) {
	source := []byte("<?php namespace Demo; function configure(int $mode = 0): void {}")
	nodes, _ := syntax.ParseAndLower(source)
	ctx := &AnalysisContext{Resolver: BuildProjectIndex(map[string][]ast.Node{"test.php": nodes})}
	scope := &functionScope{functionScopeContext: &functionScopeContext{typeCtx: FileTypeContext{Namespace: "Demo"}}}
	call := &ast.FunctionCallNode{Name: &ast.IdentifierNode{Value: "configure"}}
	b.ReportAllocs()
	for b.Loop() {
		var issues []AnalysisIssue
		checkFunctionCallArgTypes(call, scope, ctx, "test.php", &issues)
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	}
}

// Use a resolved signature and a single named optional argument.
func BenchmarkNamedArgumentType(b *testing.B) {
	method := ResolvedMethod{
		Name: "accept",
		Params: []ResolvedParam{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"},
			{Name: "c", Type: "int"}, {Name: "d", Type: "int"},
			{Name: "e", Type: "int"}, {Name: "f", Type: "int"},
			{Name: "g", Type: "int"}, {Name: "h", Type: "int"},
			{Name: "i", Type: "int"}, {Name: "j", Type: "int"},
		},
	}
	args := []ast.Node{&ast.NamedArgumentNode{Name: "j", Value: &ast.IntegerLiteral{Value: 1}}}
	b.ReportAllocs()
	for b.Loop() {
		var issues []AnalysisIssue
		checkResolvedCallArgTypes("Function accept", method, args, nil, nil, "test.php", &issues, "")
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	}
}

// Exercise several named arguments on a small resolved signature.
func BenchmarkSmallNamedArgumentTypes(b *testing.B) {
	method := ResolvedMethod{
		Name: "accept",
		Params: []ResolvedParam{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"},
			{Name: "c", Type: "int"}, {Name: "d", Type: "int"},
			{Name: "e", Type: "int"}, {Name: "f", Type: "int"},
			{Name: "g", Type: "int"}, {Name: "h", Type: "int"},
			{Name: "i", Type: "int"}, {Name: "j", Type: "int"},
		},
	}
	args := make([]ast.Node, 0, 3)
	for _, name := range []string{"j", "g", "b"} {
		args = append(args, &ast.NamedArgumentNode{Name: name, Value: &ast.IntegerLiteral{Value: 1}})
	}
	b.ReportAllocs()
	for b.Loop() {
		var issues []AnalysisIssue
		checkResolvedCallArgTypes("Function accept", method, args, nil, nil, "test.php", &issues, "")
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	}
}

// Scalar assignment and argument checks often compare single-atom types.
func BenchmarkSingleAtomTypeCompatibility(b *testing.B) {
	want := ParseType("string")
	got := ParseType("'ready'")
	b.ReportAllocs()
	for b.Loop() {
		if !want.Accepts(got) {
			b.Fatal("a literal string must satisfy string")
		}
	}
}

// Ordinary class signatures name concrete types and need no parent lookup.
func BenchmarkBindConcreteMethodType(b *testing.B) {
	source := []byte("<?php class Base {} class Child extends Base {}")
	nodes, _ := syntax.ParseAndLower(source)
	ctx := &AnalysisContext{Resolver: BuildProjectIndex(map[string][]ast.Node{"test.php": nodes})}
	b.ReportAllocs()
	for b.Loop() {
		if typ := bindCalleeSignatureType("int", "Child", "Child", ctx); !typ.hasBuiltin("int") {
			b.Fatal("expected int")
		}
	}
}

// Compare branch selection for a built-in PHPDoc condition at a known call.
func BenchmarkConditionalBuiltinReturn(b *testing.B) {
	params := []ResolvedParam{{Name: "flag", Type: "bool"}}
	args := []ast.Node{&ast.BooleanLiteral{Value: true}}
	b.ReportAllocs()
	for b.Loop() {
		result := phpDocConditionalReturnTypeForCall("($flag is true ? int : string)", params, args, nil, nil)
		if !result.hasBuiltin("int") || result.hasBuiltin("string") {
			b.Fatal("expected the int branch")
		}
	}
}
