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
			{8, 21, 8, 28, "second"},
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
			checkCallablePropertyLocations(t, path, src, tc.want)
		})
	}
}

func TestPropertyCallableLocationsInMultiPropertyDeclaration(t *testing.T) {
	// Keep the non-idiomatic syntax in a parser regression, separate from the
	// PHP fixtures used to prove diagnostic parity for standalone properties.
	src := []byte(`<?php
class C {
    public callable
        $first,
        $second;
    public ?/* retained trivia */CaLlAbLe $nullable;
}
`)
	checkCallablePropertyLocations(t, "mixed-case-multi-property.php", src, []callablePropertyRange{
		{4, 9, 4, 15, "first"},
		{5, 9, 5, 16, "second"},
		{6, 43, 6, 52, "nullable"},
	})
}

func checkCallablePropertyLocations(t *testing.T, path string, src []byte, want []callablePropertyRange) {
	t.Helper()
	_, compact := syntax.ParseCompactForAnalysis(src)
	for _, mode := range []struct {
		name string
		res  *syntax.ParseResult
	}{
		{"full", syntax.Parse(src)},
		{"index", syntax.ParseForIndex(src)},
		{"compact", compact},
	} {
		t.Run(mode.name, func(t *testing.T) {
			if len(mode.res.Diagnostics) != 0 {
				t.Fatalf("unexpected parse diagnostics: %v", mode.res.Diagnostics)
			}
			assertCallablePropertyRanges(t, checkPropertyCallableTypeIssuesFromParsed(path, mode.res), want)
			assertCallablePropertyRanges(t, collectFusedFlatCSTDiagnostics(path, mode.res, nil).propertyCallable, want)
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
