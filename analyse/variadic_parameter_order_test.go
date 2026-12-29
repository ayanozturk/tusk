package analyse

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func TestVariadicParameterOrder(t *testing.T) {
	fixtures := "../testdata/diagnostic-differential"
	for _, tc := range []struct {
		file  string
		lines []int
	}{
		{"variadic-parameter-order.php", []int{3, 3, 12, 18, 23, 30, 36, 39, 42, 48, 55, 64}},
		{"variadic-parameter-order-clean.php", nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(fixtures, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			nodes, parsed := syntax.ParseCompactForAnalysis(content)
			if len(parsed.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", parsed.Diagnostics)
			}
			if syntax.Print(parsed.File.Root) != string(content) {
				t.Fatal("variadic declaration fixture did not round-trip")
			}
			for level := 0; level <= 10; level++ {
				ctx := &AnalysisContext{Content: content, Parsed: parsed, AnalysisLevel: &level}
				issues := RunAnalysisRulesWithContext(tc.file, nodes, ctx)
				var lines []int
				for _, issue := range issues {
					if issue.Message == variadicNotLastMessage {
						if issue.Code != level0LanguageCode {
							t.Errorf("level %d: unexpected code %q for variadic parameter", level, issue.Code)
						}
						lines = append(lines, issue.Line)
					}
				}
				if !slices.Equal(lines, tc.lines) {
					t.Errorf("level %d: diagnostic lines %v, want %v", level, lines, tc.lines)
				}
			}
		})
	}
}
