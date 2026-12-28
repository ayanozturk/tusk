package analyse

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func TestUnsetCastMatchesReviewedContextsAtEveryLevel(t *testing.T) {
	for _, example := range []struct {
		file string
		want []int
	}{
		{"unset-cast-all-contexts.php", []int{4, 5, 6, 7, 8, 9, 12, 17, 19}},
		{"unset-cast-clean.php", nil},
	} {
		path := filepath.Join("..", "testdata", "diagnostic-differential", example.file)
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		nodes, parsed := syntax.ParseAndLower(content)
		if len(parsed.Diagnostics) != 0 {
			t.Fatalf("fixture did not parse: %v", parsed.Diagnostics)
		}
		index := BuildProjectIndex(map[string][]ast.Node{path: nodes})
		for level := 0; level <= 10; level++ {
			ctx := &AnalysisContext{AnalysisLevel: &level, Resolver: index, Content: content, Parsed: parsed}
			var got []int
			for _, issue := range RunAnalysisRulesWithContext(path, nodes, ctx) {
				if issue.Code == level0LanguageCode && strings.Contains(strings.ToLower(issue.Message), "cannot cast to unset.") {
					got = append(got, issue.Line)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, example.want) {
				t.Errorf("%s level %d: got %v, want %v", example.file, level, got, example.want)
			}
		}
	}
}

func TestUnsetKeywordPrefilter(t *testing.T) {
	for _, s := range []string{"unset", "uNsEt", "UNSET", "( unset )", "xxxxxxxxuunset", "fooUnsetBar"} {
		if !containsUnsetKeyword([]byte(s)) {
			t.Errorf("false negative: %q", s)
		}
	}
	for _, s := range []string{"", "uns", "unse", "unseX", "use", "u", "UNSE", "case 1: return 3;"} {
		if containsUnsetKeyword([]byte(s)) {
			t.Errorf("unexpected candidate: %q", s)
		}
	}
}
