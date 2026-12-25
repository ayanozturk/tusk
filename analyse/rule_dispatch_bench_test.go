package analyse

import (
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

// Compare the single-file fallback with callers that already have a project.
// Parsing and initial project construction are outside the timed loop.
func BenchmarkRuleDispatch(b *testing.B) {
	src := []byte(benchmarkFixtureSource)
	nodes, parsed := syntax.ParseAndLower(src)
	idx := BuildProjectIndex(map[string][]ast.Node{"sample.php": nodes})
	for _, tc := range []struct {
		name     string
		level    int
		resolver SymbolResolver
	}{
		{"SingleFile", 5, nil},
		{"Indexed", 5, idx},
		{"Disabled", -1, idx},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				ctx := &AnalysisContext{Content: src, Parsed: parsed, AnalysisLevel: &tc.level, Resolver: tc.resolver}
				RunAnalysisRulesWithContext("sample.php", nodes, ctx)
			}
		})
	}
}
