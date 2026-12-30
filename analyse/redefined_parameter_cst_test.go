package analyse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func repeatedParameterCase(name string, findings ...declarationFinding) declarationCase {
	return declarationCase{name: name, want: findings}
}

func repeatedParameterFinding(line int, name string) declarationFinding {
	return declarationFinding{Line: line, Message: "Redefinition of parameter $" + name + "."}
}

var directRepeatedParameterCases = []declarationCase{
	repeatedParameterCase("redefined-parameter-direct",
		repeatedParameterFinding(3, "a"), repeatedParameterFinding(3, "a"),
		repeatedParameterFinding(5, "repeat"), repeatedParameterFinding(9, "x"),
		repeatedParameterFinding(10, "x"), repeatedParameterFinding(11, "same"), repeatedParameterFinding(12, "x")),
	repeatedParameterCase("redefined-parameter-reachability",
		repeatedParameterFinding(6, "a"), repeatedParameterFinding(8, "b"), repeatedParameterFinding(10, "v")),
	repeatedParameterCase("redefined-parameter-attributes",
		repeatedParameterFinding(3, "repeat"), repeatedParameterFinding(7, "a"), repeatedParameterFinding(8, "x"),
		repeatedParameterFinding(9, "v"), repeatedParameterFinding(9, "v")),
	repeatedParameterCase("redefined-parameter-wide", repeatedParameterFinding(3, "a"), repeatedParameterFinding(3, "j")),
	repeatedParameterCase("redefined-parameter-clean"),
}

func TestRedefinedParameterRule(t *testing.T) {
	cases := append(append([]declarationCase(nil), directRepeatedParameterCases...), repeatedParameterCase("redefined-parameter-trait"))
	testDeclarationEngine(t, cases, func(i AnalysisIssue) bool {
		return i.Code == level0LanguageCode && strings.HasPrefix(i.Message, "Redefinition of parameter $")
	})
}

func TestRedefinedParameterReference(t *testing.T) {
	cases := append(append([]declarationCase(nil), directRepeatedParameterCases...), repeatedParameterCase("redefined-parameter-trait", repeatedParameterFinding(4, "x"), repeatedParameterFinding(4, "x")))
	testDeclarationReference(t, "parameter.duplicate", cases)
}

func BenchmarkScopedDeclarationFusion(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php class Bench {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&src, "function m%d(int $a, int $b, int $c, int $d): int { switch ($a) { case 1: return $b; default: return $c; } }\n", i)
	}
	src.WriteString("}")
	parsed := syntax.Parse([]byte(src.String()))
	if len(parsed.Diagnostics) != 0 {
		b.Fatalf("bad fixture: %v", parsed.Diagnostics)
	}
	b.Run("Separate", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendEnumCaseScopeIssues("bench.php", parsed, &issues)
			appendRedefinedParameterIssues("bench.php", parsed, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
	b.Run("Fused", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendScopedDeclarationChecks("bench.php", parsed, declarationChecks{cases: true, parameters: true}, &issues)
		}
		if len(issues) != 0 {
			b.Fatal(issues)
		}
	})
}
