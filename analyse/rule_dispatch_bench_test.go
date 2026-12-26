package analyse

import (
	"fmt"
	"strings"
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

// Isolate ancestry lookup costs from parsing and project indexing.
func BenchmarkClassModelNoParent(b *testing.B) {
	nodes, _ := syntax.ParseAndLower([]byte(`<?php
    class Formatter {
        public function render(): string { return ""; }
        public function reset(): void {}
        public function append(string $s): void {}
        public function size(): int { return 0; }
    }`))
	idx := BuildProjectIndex(map[string][]ast.Node{"sample.php": nodes})
	ft := CollectFileTypeContext(nodes)
	ctx := &AnalysisContext{Resolver: idx}
	var issues []AnalysisIssue
	for b.Loop() {
		issues = issues[:0]
		for _, node := range nodes {
			appendClassModelOnNode("sample.php", node, ft, ctx, &issues)
		}
	}
	if len(issues) != 0 {
		b.Fatal(issues)
	}
}

// Ordinary functions need constant and nullability checks but have neither
// constructor parameters nor closure captures to check for unused inputs.
func BenchmarkLevel1Core(b *testing.B) {
	src := []byte(benchmarkFixtureSource)
	nodes, parsed := syntax.ParseAndLower(src)
	idx := BuildProjectIndex(map[string][]ast.Node{"sample.php": nodes})
	b.ReportAllocs()
	for b.Loop() {
		ctx := &AnalysisContext{Content: src, Parsed: parsed, Resolver: idx}
		checkLevel1Core("sample.php", nodes, ctx)
	}
}

// Exercise repeated unused-parameter candidates in a single parsed file.
// Half of the constructors are exempt because their class is an attribute.
func BenchmarkConstructorAttributes(b *testing.B) {
	var source strings.Builder
	source.WriteString("<?php\n")
	for i := 0; i < 32; i++ {
		if i%2 == 0 {
			source.WriteString("#[\\Attribute]\n")
		}
		fmt.Fprintf(&source, "class Item%d { public function __construct(string $unused) {} }\n", i)
	}
	src := []byte(source.String())
	nodes, parsed := syntax.ParseAndLower(src)
	idx := BuildProjectIndex(map[string][]ast.Node{"sample.php": nodes})
	b.ReportAllocs()
	for b.Loop() {
		ctx := &AnalysisContext{Content: src, Parsed: parsed, Resolver: idx}
		if issues := checkLevel1Core("sample.php", nodes, ctx); len(issues) != 16 {
			b.Fatalf("expected 16 diagnostics, got %d", len(issues))
		}
	}
}
