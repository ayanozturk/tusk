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
