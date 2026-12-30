package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

var abstractPrivateMethodCases = []declarationCase{
	{"abstract-private-method-positive", []declarationFinding{
		{4, abstractPrivateMethodMessage("AbstractPrivateNew\\Base", "hidden")},
		{5, abstractPrivateMethodMessage("AbstractPrivateNew\\Base", "Tagged")},
		{7, abstractPrivateMethodMessage("AbstractPrivateNew\\Base", "Multiline")},
		{16, abstractPrivateMethodMessage("AbstractPrivateNew\\Contract", "Explicit")},
		{17, abstractPrivateMethodMessage("AbstractPrivateNew\\Contract", "InterfaceTagged")},
		{24, abstractPrivateMethodMessage("AbstractPrivateNew\\Nested", "inner")},
		{28, abstractPrivateMethodMessage("GlobalAbstractPrivate", "hidden")},
	}},
	{"abstract-private-method-clean", nil},
	{"abstract-private-method-unreachable", []declarationFinding{
		{4, abstractPrivateMethodMessage("AbstractPrivateUnreachable\\Later", "hidden")},
	}},
}

func isAbstractPrivateMethodFinding(i AnalysisIssue) bool {
	return i.Code == level0ClassModelCode && strings.HasPrefix(i.Message, "Private method ") && strings.HasSuffix(i.Message, "() cannot be abstract.")
}

func TestAbstractPrivateMethodRule(t *testing.T) {
	testDeclarationEngine(t, abstractPrivateMethodCases, isAbstractPrivateMethodFinding)
}

func TestAbstractPrivateMethodReference(t *testing.T) {
	testDeclarationReference(t, "method.abstractPrivate", abstractPrivateMethodCases)
}

// Compare extraction of the same declaration findings without lowering full
// parameter signatures. The analyzer still uses AST class metadata for other
// rules; this benchmark does not claim whole-file throughput gains.
func BenchmarkAbstractPrivateMethodClean(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php abstract class Bench {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&src, "abstract protected function read%d(int|string $id, array $data): void;\n", i)
	}
	src.WriteString("}")
	parsed := syntax.Parse([]byte(src.String()))
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindClassDecl)
	b.Run("Lower", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			class := syntax.LowerClassLikeContextNode(decl, parsed.File)
			appendLoweredAbstractPrivateMethods(class, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("CST", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendAbstractPrivateClassMethods("bench.php", decl, FileTypeContext{}, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}

func appendLoweredAbstractPrivateMethods(class *ast.ClassNode, issues *[]AnalysisIssue) {
	for _, item := range class.Methods {
		method, ok := item.(*ast.FunctionNode)
		if ok && method.Modifiers.HasName("abstract") && method.Modifiers.Visibility() == "private" {
			*issues = append(*issues, attributedMethodIssue("bench.php", method, method.Attributes, abstractPrivateMethodMessage(class.Name, method.Name)))
		}
	}
}
