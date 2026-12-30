package analyse

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func reservedClassConstantCase(name string, lines ...int) declarationCase {
	out := declarationCase{name: name}
	for _, line := range lines {
		out.want = append(out.want, declarationFinding{Line: line, Message: reservedClassConstantMessage})
	}
	return out
}

func TestReservedClassConstantNameRule(t *testing.T) {
	testDeclarationEngine(t, []declarationCase{
		reservedClassConstantCase("class-constant-reserved-name", 4, 5, 7, 10, 11, 12),
		reservedClassConstantCase("class-constant-reserved-name-clean"),
		// Consumer-scoped trait diagnostics must not be faked as one
		// standalone finding from this file's const declarations.
		reservedClassConstantCase("class-constant-reserved-name-used-trait"),
	}, func(i AnalysisIssue) bool {
		return i.Code == level0ClassModelCode && i.Message == reservedClassConstantMessage
	})
}

func TestReservedClassConstantNameReference(t *testing.T) {
	testDeclarationReference(t, "classConstant.class", []declarationCase{
		reservedClassConstantCase("class-constant-reserved-name", 4, 5, 7, 10, 11, 12),
		reservedClassConstantCase("class-constant-reserved-name-clean"),
		reservedClassConstantCase("class-constant-reserved-name-used-trait", 3, 3),
	})
}

func BenchmarkReservedClassConstantNameClean(b *testing.B) {
	src := []byte("<?php class Holder { const First = 0, " + strings.Repeat("Other = ['word' => self::class], ", 64) + "Last = 1; }")
	parsed := syntax.Parse(src)
	var decl *syntax.RedNode
	syntax.Walk(parsed.File.Root, func(n *syntax.RedNode) bool {
		if n.Kind() == syntax.KindClassConstDecl {
			decl = &syntax.RedNode{File: n.File, Green: n.Green, Offset: n.Offset}
			return false
		}
		return true
	})
	if decl == nil || len(parsed.Diagnostics) != 0 {
		b.Fatalf("bad fixture: %v", parsed.Diagnostics)
	}
	b.Run("Lower", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			for _, c := range syntax.LowerClassConstDeclNode(decl, parsed.File) {
				constant, ok := c.(*ast.ConstantNode)
				if ok && strings.EqualFold(constant.Name, "class") {
					issues = append(issues, issueSpan("bench.php", constant, level0ClassModelCode, reservedClassConstantMessage))
				}
			}
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("CST", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendReservedClassConstantNames("bench.php", decl, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}
