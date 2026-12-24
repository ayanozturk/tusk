package analyse

import (
	"github.com/ayanozturk/tusk/ast"
	"testing"
)

func TestFunctionTemplateReturnBindsDirectArguments(t *testing.T) {
	const declarations = `<?php
namespace Helpers;
/**
 * @template Value
 * @param Value $value
 * @return Value
 */
function identity($value) { return $value; }
`
	const calls = `<?php
namespace Consumer;
use function Helpers\identity as preserve;
function acceptInt(int $value): void {}
function clean(int $value): int {
    acceptInt(preserve(value: $value));
    return preserve($value);
}
function wrong(): int {
    acceptInt(preserve('wrong'));
    return preserve('wrong');
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"helpers.php": declarations, "consumer.php": calls}, 5)
	var args, returns int
	for _, issue := range issues {
		if issue.Filename != "consumer.php" {
			continue
		}
		if issue.Code == "A.ARG.TYPE" {
			args++
			if issue.Line != 10 {
				t.Errorf("unexpected argument mismatch: %#v", issue)
			}
		}
		if issue.Code == "A.RETURN.TYPE" {
			returns++
			if issue.Line != 11 {
				t.Errorf("unexpected return mismatch: %#v", issue)
			}
		}
	}
	if args != 1 || returns != 1 {
		t.Fatalf("want one wrong argument and one wrong return, got %#v", issues)
	}
}

func TestFunctionTemplateReturnBindingBoundaries(t *testing.T) {
	function := ResolvedFunction{TemplateParams: []string{"Value"}, TemplateBounds: []string{"int|string"}, Params: []ResolvedParam{{Name: "values", Type: "Value", IsVariadic: true}}}
	scope := &functionScope{}
	scope.setVariable("number", ParseType("int"))
	scope.setVariable("text", ParseType("string"))
	bindings := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "number"}, &ast.VariableNode{Name: "text"}}, scope, nil)
	if got := ParseType(bindings["Value"]); !got.Accepts(ParseType("int")) || !got.Accepts(ParseType("string")) || got.Accepts(ParseType("bool")) {
		t.Fatalf("repeated template arguments must join, got %q", bindings["Value"])
	}
	if got := bindCallSiteFunctionTemplates(function, nil, nil, nil)["Value"]; got != "int|string" {
		t.Fatalf("unbound template must retain its bound, got %q", got)
	}
	function.TemplateBounds = nil
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.UnpackedArgumentNode{}}, nil, nil)["Value"]; got != "mixed" {
		t.Fatalf("unresolved unpacked template must stay unknown, got %q", got)
	}
	function.Params[0].Type = "array<Value>"
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "number"}}, scope, nil)["Value"]; got != "mixed" {
		t.Fatalf("structured parameter must not bind to the whole argument, got %q", got)
	}
	function.TemplateParams = nil
	if got := bindCallSiteFunctionTemplates(function, nil, nil, nil); got != nil {
		t.Fatalf("non-generic function must not infer bindings: %#v", got)
	}
}

func TestFunctionTemplateBindingFromStructuredGenericParameters(t *testing.T) {
	function := ResolvedFunction{
		TemplateParams: []string{"Value"},
		Params:         []ResolvedParam{{Name: "values", Type: "list<Value>"}},
	}
	scope := &functionScope{}
	scope.setGenericContext("values", GenericInstance{ClassName: "list", TypeArguments: []string{"string"}})
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "values"}}, scope, nil)["Value"]; got != "string" {
		t.Fatalf("list template binding = %q, want string", got)
	}

	function.Params[0].Type = "array<Value>"
	scope.setGenericContext("values", GenericInstance{ClassName: "array", TypeArguments: []string{"int", "string"}})
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "values"}}, scope, nil)["Value"]; got != "string" {
		t.Fatalf("array value template binding = %q, want string", got)
	}

	function.Params[0].Type = "Box<list<Value>>"
	scope.setGenericContext("values", GenericInstance{ClassName: "Box", TypeArguments: []string{"list<string>"}})
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "values"}}, scope, nil)["Value"]; got != "string" {
		t.Fatalf("nested generic template binding = %q, want string", got)
	}

	function.Params[0].Type = "list<Value>"
	scope.setGenericContext("values", GenericInstance{ClassName: "Collection", TypeArguments: []string{"string"}})
	if got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "values"}}, scope, nil)["Value"]; got != "mixed" {
		t.Fatalf("incompatible generic shape must remain conservative, got %q", got)
	}
}

func TestFunctionTemplateReturnBindsStructuredParameter(t *testing.T) {
	const source = `<?php
/**
 * @template Value
 * @param list<Value> $values
 * @return Value
 */
function firstValue(array $values) { return $values[0]; }

/** @param list<string> $values */
function clean(array $values): string { return firstValue($values); }

/** @param list<string> $values */
function wrong(array $values): int { return firstValue($values); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"structured-template.php": source}, 5)
	var returns []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.RETURN.TYPE" {
			returns = append(returns, issue)
		}
	}
	if len(returns) != 1 || returns[0].Line != 13 {
		t.Fatalf("want only the structured-template string-to-int return mismatch at line 13, got %#v", returns)
	}
}

func TestStructuredFunctionTemplateArgumentsRespectDeclaredBounds(t *testing.T) {
	const source = `<?php
/**
 * @template Value of int
 * @param list<Value> $values
 * @return Value
 */
function boundedValue(array $values) { return $values[0]; }

/** @param list<string> $values */
function wrong(array $values): string { return boundedValue($values); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"structured-template-bound.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 || mismatches[0].Line != 10 {
		t.Fatalf("want one bounded structured-template argument mismatch at line 10, got %#v", mismatches)
	}
	var returns []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.RETURN.TYPE" {
			returns = append(returns, issue)
		}
	}
	if len(returns) != 1 || returns[0].Line != 10 {
		t.Fatalf("invalid template arguments must retain the return bound, got %#v", returns)
	}
}

func TestFunctionTemplateReturnBindsCallableVariable(t *testing.T) {
	const source = `<?php
/**
 * @template Result
 * @param callable(): Result $factory
 * @return Result
 */
function evaluate(callable $factory) { return $factory(); }
function acceptInt(int $value): void {}
/** @param callable(): int $factory */
function clean(callable $factory): int {
    acceptInt(evaluate($factory));
    return evaluate($factory);
}
/** @param callable(): string $factory */
function wrong(callable $factory): int {
    acceptInt(evaluate($factory));
    return evaluate($factory);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"callable.php": source}, 5)
	var args, returns int
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			args++
			if issue.Line != 16 {
				t.Errorf("unexpected argument mismatch: %#v", issue)
			}
		}
		if issue.Code == "A.RETURN.TYPE" {
			returns++
			if issue.Line != 17 {
				t.Errorf("unexpected return mismatch: %#v", issue)
			}
		}
	}
	if args != 1 || returns != 1 {
		t.Fatalf("want only the string-returning callable mismatches, got %#v", issues)
	}
}

func TestFunctionTemplateBindingFromNullableGenericParameters(t *testing.T) {
	for _, tc := range []struct {
		name  string
		param string
		want  string
	}{
		{"nullable shorthand", "?list<Value>", "string"},
		{"null last", "list<Value>|null", "string"},
		{"null first", "null|list<Value>", "string"},
		{"competing generic arms", "list<Value>|list<int>", "mixed"},
		{"unhandled scalar union", "list<Value>|string", "mixed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			function := ResolvedFunction{
				TemplateParams: []string{"Value"},
				Params:         []ResolvedParam{{Name: "values", Type: tc.param}},
			}
			scope := &functionScope{}
			scope.setGenericContext("values", GenericInstance{ClassName: "list", TypeArguments: []string{"string"}})
			got := bindCallSiteFunctionTemplates(function, []ast.Node{&ast.VariableNode{Name: "values"}}, scope, nil)["Value"]
			if got != tc.want {
				t.Fatalf("template binding = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFunctionTemplateBindingFromNullableNestedGenericParameters(t *testing.T) {
	function := ResolvedFunction{
		TemplateParams: []string{"Value"},
		Params:         []ResolvedParam{{Name: "groups"}},
	}
	scope := &functionScope{}
	scope.setGenericContext("groups", GenericInstance{ClassName: "list", TypeArguments: []string{"list<string>"}})
	args := []ast.Node{&ast.VariableNode{Name: "groups"}}
	for _, tc := range []struct{ parameter, want string }{
		{"list<list<Value>|null>", "string"},
		{"list<null|list<Value>>", "string"},
		{"list<?list<Value>>", "string"},
		{"list<list<Value>|string>", "mixed"},
		{"list<list<Value>|iterable<Value>>", "mixed"},
	} {
		t.Run(tc.parameter, func(t *testing.T) {
			function.Params[0].Type = tc.parameter
			if got := bindCallSiteFunctionTemplates(function, args, scope, nil)["Value"]; got != tc.want {
				t.Fatalf("nested template binding = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFunctionTemplateBindingFromNullableActualNestedGeneric(t *testing.T) {
	for _, tc := range []struct{ name, expected, actual, bound, want string }{
		{"union actual", "list<Value>|null", "list<string>|null", "mixed", "string"},
		{"nullable shorthand actual", "list<Value>|null", "?list<string>", "mixed", "string"},
		{"nullable shorthand expected", "?list<Value>", "null|(list<string>)", "mixed", "string"},
		{"nested nullable generic", "?list<list<Value>|null>", "list<?list<string>>|null", "mixed", "string"},
		{"non-nullable expected", "list<Value>", "list<string>|null", "mixed", "mixed"},
		{"non-nullable expected and question actual", "list<Value>", "?list<string>", "mixed", "mixed"},
		{"null-only actual", "list<Value>|null", "null", "mixed", "mixed"},
		{"actual other arm", "list<Value>|null", "list<string>|int|null", "mixed", "mixed"},
		{"expected other arm", "list<Value>|int|null", "list<string>|null", "mixed", "mixed"},
		{"actual competing generics", "list<Value>|null", "list<string>|list<int>", "mixed", "mixed"},
		{"incompatible generic", "list<Value>|null", "Collection<string>|null", "mixed", "mixed"},
		{"known non-empty list", "?non-empty-list<Value>", "?non-empty-list<string>", "mixed", "string"},
		{"actual not necessarily a list", "list<Value>|null", "iterable<string>|null", "mixed", "mixed"},
		{"normalized list parameter", "array<Value>|null", "list<string>|null", "mixed", "string"},
		{"keyed array not inferred here", "array<string, Value>|null", "list<string>|null", "mixed", "mixed"},
		{"actual not necessarily non-empty", "?non-empty-list<Value>", "?list<string>", "mixed", "mixed"},
		{"generic iterable not inferred here", "iterable<Value>|null", "list<string>|null", "mixed", "mixed"},
		{"malformed list arity", "list<Value>|null", "list<int,string>|null", "mixed", "mixed"},
		{"compatible bound retained", "?list<Value>", "?list<int>", "int|string", "int"},
		{"incompatible bound retained", "?list<Value>", "?list<bool>", "int|string", "int|string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			function := ResolvedFunction{
				TemplateParams: []string{"Value"},
				TemplateBounds: []string{tc.bound},
				Params:         []ResolvedParam{{Name: "groups", Type: "list<" + tc.expected + ">"}},
			}
			scope := &functionScope{}
			scope.setGenericContext("groups", GenericInstance{ClassName: "list", TypeArguments: []string{tc.actual}})
			args := []ast.Node{&ast.VariableNode{Name: "groups"}}
			if got := bindCallSiteFunctionTemplates(function, args, scope, nil)["Value"]; got != tc.want {
				t.Fatalf("nullable actual binding = %q, want %q", got, tc.want)
			}
		})
	}
}
