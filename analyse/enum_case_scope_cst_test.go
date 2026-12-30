package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func enumCaseScopeCase(name string, lines ...int) declarationCase {
	out := declarationCase{name: name}
	for _, line := range lines {
		out.want = append(out.want, declarationFinding{Line: line, Message: enumCaseOutsideMessage})
	}
	return out
}

var directEnumCaseScopeCases = []declarationCase{
	enumCaseScopeCase("enum-case-scope-direct", 3, 4, 7),
	enumCaseScopeCase("enum-case-scope-nested", 4, 11, 14),
	enumCaseScopeCase("enum-case-scope-attributed", 4, 8, 11),
}

func TestEnumCaseScopeRule(t *testing.T) {
	cases := append(append([]declarationCase(nil), directEnumCaseScopeCases...), enumCaseScopeCase("enum-case-scope-trait"))
	testDeclarationEngine(t, cases, func(i AnalysisIssue) bool {
		return i.Code == level0ClassModelCode && i.Message == enumCaseOutsideMessage
	})
}

func TestEnumCaseScopeReference(t *testing.T) {
	cases := append(append([]declarationCase(nil), directEnumCaseScopeCases...), enumCaseScopeCase("enum-case-scope-trait", 4, 4, 4))
	testDeclarationReference(t, "enum.caseOutsideOfEnum", cases)
}

// Compare inspection of the same clean class; the naive CST walk visits each
// method subtree even though only direct class members can be case declarations.
func BenchmarkEnumCaseScopeClean(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php class Bench {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&src, "function m%d(int $a): int { switch ($a) { case 1: return 1; default: return 0; } }\n", i)
	}
	src.WriteString("}")
	parsed := syntax.Parse([]byte(src.String()))
	decl := benchmarkDeclarationNode(b, parsed, syntax.KindClassDecl)
	b.Run("Walk", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			syntax.Walk(decl, func(n *syntax.RedNode) bool {
				if n.Kind() == syntax.KindEnumCase {
					issues = append(issues, issueSpanRed("bench.php", n, level0ClassModelCode, enumCaseOutsideMessage))
				}
				return true
			})
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("Members", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendOutsideEnumMemberCases("bench.php", decl, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}
