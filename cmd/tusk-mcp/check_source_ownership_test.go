package main

import (
	"testing"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/diag"
	"github.com/ayanozturk/tusk/syntax"
)

func TestMCPDiagnosticsRetainOnlyRequestedPhysicalSource(t *testing.T) {
	src := []byte("<?php\n$🙂 = 1;\n")
	res := syntax.Parse(src)
	local := analyse.AnalysisIssue{
		Filename: "source.php", Line: 2, Column: 2, EndLine: 2, EndColumn: 3,
		Code: "Level0.Language", Message: "source diagnostic",
	}
	foreign := local
	foreign.Filename = "consumer.php"
	foreign.Message = "not local"
	values := appendLocalAnalysisDiagnostics(nil, "source.php", src, []analyse.AnalysisIssue{foreign, local, local})
	if len(values) != 2 || values[0].Filename != "source.php" || values[0].Span != (diag.ByteSpan{Start: 7, End: 11}) || values[0] != values[1] {
		t.Fatalf("physical source or duplicate span lost: %#v", values)
	}
	got, err := findings(res.File, values, Page{})
	if err != nil || got.Total != 2 || len(got.Items) != 2 || got.Items[0].Line != 2 || got.Items[0].Column != 2 ||
		got.Items[0].Start != 7 || got.Items[0].End != 11 || got.Items[0] != got.Items[1] {
		t.Fatalf("MCP finding pagination changed source/multiplicity: %#v, %v", got, err)
	}
}
