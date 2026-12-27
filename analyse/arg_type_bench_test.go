package analyse

import (
	"testing"

	"github.com/ayanozturk/tusk/ast"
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
