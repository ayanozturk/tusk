package analyse

import (
	"os"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

type callablePropertyRange struct {
	line, column, endLine, endColumn int
	name                             string
}

func TestPropertyCallablePhysicalLocations(t *testing.T) {
	cases := []struct {
		name string
		want []callablePropertyRange
	}{
		{"locations", []callablePropertyRange{
			{5, 9, 5, 16, "single"},
			{7, 9, 7, 15, "first"},
			{8, 9, 8, 16, "second"},
			{9, 43, 9, 52, "nullable"},
			{10, 50, 10, 56, "union"},
			{12, 9, 13, 22, "promoted"},
		}},
		{"attributed", []callablePropertyRange{{8, 9, 8, 18, "callback"}}},
		{"dnf", []callablePropertyRange{{6, 27, 6, 33, "union"}}},
		{"clean", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := "../testdata/phpstan-rules/audit/callable-property-" + tc.name + ".php"
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, compact := syntax.ParseCompactForAnalysis(src)
			for _, res := range []*syntax.ParseResult{syntax.Parse(src), syntax.ParseForIndex(src), compact} {
				if len(res.Diagnostics) != 0 {
					t.Fatalf("unexpected parse diagnostics: %v", res.Diagnostics)
				}
				direct := checkPropertyCallableTypeIssuesFromParsed(path, res)
				fused := collectFusedFlatCSTDiagnostics(path, res, nil).propertyCallable
				assertCallablePropertyRanges(t, direct, tc.want)
				assertCallablePropertyRanges(t, fused, tc.want)
			}
		})
	}
}

func assertCallablePropertyRanges(t *testing.T, issues []AnalysisIssue, want []callablePropertyRange) {
	t.Helper()
	if len(issues) != len(want) {
		t.Fatalf("got %d callable diagnostics, want %d: %+v", len(issues), len(want), issues)
	}
	for i, r := range want {
		got := issues[i]
		if got.Code != level0PropertyCallableTypeCode || got.Line != r.line || got.Column != r.column ||
			got.EndLine != r.endLine || got.EndColumn != r.endColumn || got.Message != callablePropertyMessage(r.name) {
			t.Fatalf("diagnostic %d = %+v, want %+v", i, got, r)
		}
	}
}
