package analyse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func TestPHPStanTraitAttributeRule(t *testing.T) {
	cases := []struct {
		name string
		want []int
	}{
		{"direct", []int{2, 4}},
		{"names", []int{5, 7}},
		{"contexts", []int{2, 7, 11}},
		{"conditions", []int{2, 3}},
		{"groups", []int{2, 6, 8}},
		{"bracketed", []int{4, 10, 17}},
		{"order", []int{6}},
		{"switch", []int{4}},
		{"unbracketed", []int{4, 9}},
		{"aliases", []int{4, 9}},
		{"clean-simple", nil},
		{"clean", nil},
		{"nested-unused-trait", nil},
		{"nested-used-trait", nil}, // audited, unsupported consumer contexts
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("..", "testdata", "phpstan-rules", "audit", "trait-attribute-"+tc.name+".json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var source string
			if err := json.Unmarshal(raw, &source); err != nil {
				t.Fatal(err)
			}
			content := []byte(source)
			nodes, parsed := syntax.ParseCompactForAnalysis(content)
			if len(parsed.Diagnostics) > 0 || syntax.Print(parsed.File.Root) != source {
				t.Fatalf("parse/identity failure: %v", parsed.Diagnostics)
			}
			for level := 0; level <= 10; level++ {
				ctx := &AnalysisContext{Content: content, Parsed: parsed, AnalysisLevel: &level}
				issues := RunAnalysisRulesWithContext(tc.name+".php", nodes, ctx)
				var got []int
				for _, issue := range issues {
					if issue.Code == level0LanguageCode && issue.Message == traitAttributeMessage {
						got = append(got, issue.Line)
					}
				}
				if !slices.Equal(got, tc.want) {
					t.Fatalf("level %d: got %v, want %v", level, got, tc.want)
				}
			}
		})
	}
}

// The false-positive prefilter case deliberately contains a trait spelling
// and real attribute but no trait declaration. It exercises the otherwise
// hot recursive walk without requiring red names or issue spans.
func TestTraitAttributeNoMatchAllocationBudget(t *testing.T) {
	source := []byte("<?php\n// trait spelling\n#[Other]\nclass C { public function f(): void { echo 1; } }\n")
	parsed := syntax.Parse(source)
	if len(parsed.Diagnostics) != 0 {
		t.Fatal(parsed.Diagnostics)
	}
	allocations := testing.AllocsPerRun(100, func() {
		var issues []AnalysisIssue
		appendTraitAttributeIssues("no-match.php", parsed, &issues)
		if len(issues) != 0 {
			t.Fatal(issues)
		}
	})
	if allocations > 1 {
		t.Fatalf("attribute scan without name/issue positions allocated %.1f times", allocations)
	}
}

func BenchmarkTraitAttributeDiagnosticPath(b *testing.B) {
	cases := []struct {
		name, source string
	}{
		{"no-attributes", "<?php\ntrait Plain { public function f(): void { echo 1; } }\n"},
		{"prefilter-false-positive", "<?php\n// trait spelling\n#[Other]\nclass C { public function f(): void { echo 1; } }\n"},
		{"direct-match", "<?php\n#[Attribute]\ntrait T {}\n"},
		{"imported-match", "<?php\nnamespace N;\nuse Attribute as Tag;\n#[Tag]\ntrait T {}\n"},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			parsed := syntax.Parse([]byte(tc.source))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var issues []AnalysisIssue
				appendTraitAttributeIssues("bench.php", parsed, &issues)
			}
		})
	}
}
