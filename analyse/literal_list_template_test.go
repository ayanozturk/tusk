package analyse

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
)

func TestCallSiteTemplateFromScalarLiteralList(t *testing.T) {
	arg := &ast.ArrayNode{Elements: []ast.Node{
		&ast.ArrayItemNode{Value: &ast.IntegerLiteral{Value: 2}},
		&ast.ArrayItemNode{Value: &ast.StringLiteral{Value: "wrong|text"}},
	}}
	function := ResolvedFunction{
		TemplateParams: []string{"Value"},
		Params:         []ResolvedParam{{Name: "values", Type: "non-empty-list<Value>"}},
	}
	method := ResolvedMethod{TemplateParams: function.TemplateParams, Params: function.Params, ReturnType: "Value"}
	args := []ast.Node{&ast.NamedArgumentNode{Name: "values", Value: arg}}
	want := ParseType("2|'wrong|text'")
	for _, got := range []string{
		bindCallSiteFunctionTemplates(function, args, nil, nil)["Value"],
		bindCallSiteMethodTemplates(method, args, nil, nil, "")["Value"],
	} {
		if ParseType(got).String() != want.String() {
			t.Errorf("literal list binds %q, want %q", got, want)
		}
	}
	function.TemplateBounds = []string{"int"}
	if got := bindCallSiteFunctionTemplates(function, args, nil, nil)["Value"]; got != "int" {
		t.Errorf("literal list must respect the declared bound; got %q", got)
	}
}

func TestCallSiteLiteralListInferenceIsConservative(t *testing.T) {
	scalar := &ast.IntegerLiteral{Value: 2}
	known := &ast.ArrayItemNode{Value: scalar}
	oversized := make([]ast.Node, 33)
	for i := range oversized {
		oversized[i] = known
	}
	for _, tc := range []struct {
		name  string
		items []ast.Node
	}{
		{"empty", nil},
		{"keyed", []ast.Node{&ast.ArrayItemNode{Key: &ast.IntegerLiteral{Value: 0}, Value: scalar}}},
		{"spread", []ast.Node{known, &ast.ArrayItemNode{Value: &ast.VariableNode{Name: "rest"}, Unpack: true}}},
		{"reference", []ast.Node{&ast.ArrayItemNode{Value: &ast.VariableNode{Name: "value"}, ByRef: true}}},
		{"partly unknown", []ast.Node{known, &ast.ArrayItemNode{Value: &ast.VariableNode{Name: "value"}}}},
		{"nested array", []ast.Node{&ast.ArrayItemNode{Value: &ast.ArrayNode{Elements: []ast.Node{known}}}}},
		{"too many", oversized},
		{"long string", []ast.Node{&ast.ArrayItemNode{Value: &ast.StringLiteral{Value: strings.Repeat("a", 257)}}}},
		{"missing item", []ast.Node{nil}},
		{"missing value", []ast.Node{&ast.ArrayItemNode{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			function := ResolvedFunction{
				TemplateParams: []string{"Value"},
				Params:         []ResolvedParam{{Type: "list<Value>"}},
			}
			args := []ast.Node{&ast.ArrayNode{Elements: tc.items}}
			if got := bindCallSiteFunctionTemplates(function, args, nil, nil)["Value"]; got != "mixed" {
				t.Fatalf("unknown list must not bind a partial type; got %q", got)
			}
		})
	}
	for _, parameter := range []string{"Box<Value>", "iterable<Value>", "array<string, Value>", "list<list<Value>>", "list<int>"} {
		t.Run(parameter, func(t *testing.T) {
			function := ResolvedFunction{
				TemplateParams: []string{"Value"},
				Params:         []ResolvedParam{{Type: parameter}},
			}
			args := []ast.Node{&ast.ArrayNode{Elements: []ast.Node{known}}}
			if got := bindCallSiteFunctionTemplates(function, args, nil, nil)["Value"]; got != "mixed" {
				t.Fatalf("unsupported parameter must not bind a literal list; got %q", got)
			}
		})
	}
}
