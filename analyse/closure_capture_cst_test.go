package analyse

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

var closureCaptureCases = []declarationCase{
	{"closure-capture-positive", []declarationFinding{
		{6, closureCaptureDuplicate("value")}, {7, closureCaptureDuplicate("value")}, {9, closureCaptureThis},
		{10, closureCaptureGlobal("_GET")}, {11, closureCaptureGlobal("_POST")}, {13, closureCaptureGlobal("GLOBALS")},
		{14, closureCaptureGlobal("_SERVER")}, {15, closureCaptureGlobal("_FILES")}, {16, closureCaptureGlobal("_COOKIE")},
		{17, closureCaptureGlobal("_SESSION")}, {18, closureCaptureGlobal("_REQUEST")}, {19, closureCaptureGlobal("_ENV")},
		{22, closureCaptureDuplicate("x")}, {22, closureCaptureDuplicate("x")}, {27, closureCaptureThis}, {27, closureCaptureDuplicate("x")},
	}},
	{"closure-capture-clean", nil},
	{"closure-capture-unreachable", []declarationFinding{{4, closureCaptureDuplicate("x")}}},
}
var closureCaptureIdentifiers = []string{"closure.useThis", "closure.useSuperGlobal", "closure.useDuplicate"}

func isClosureCaptureFinding(i AnalysisIssue) bool {
	return i.Code == level0LanguageCode && (i.Message == closureCaptureThis || strings.HasPrefix(i.Message, "Cannot use superglobal variable $") && strings.HasSuffix(i.Message, " as lexical variable.") || strings.HasPrefix(i.Message, "Cannot use lexical variable $") && strings.HasSuffix(i.Message, " since a parameter with the same name already exists."))
}
func TestClosureCaptureRule(t *testing.T) {
	testDeclarationEngine(t, closureCaptureCases, isClosureCaptureFinding)
	testDeclarationEngine(t, []declarationCase{{"closure-capture-trait", nil}}, isClosureCaptureFinding)
}
func TestClosureCaptureReference(t *testing.T) {
	cases := append([]declarationCase(nil), closureCaptureCases...)
	cases = append(cases, declarationCase{"closure-capture-trait", []declarationFinding{{3, closureCaptureDuplicate("x")}, {3, closureCaptureDuplicate("x")}}})
	binary := declarationReferenceBinary(t)
	config, paths := prepareDeclarationReference(t, cases)
	for level := 0; level <= 10; level++ {
		report := runDeclarationReference(t, binary, config, paths, level)
		for i, tc := range cases {
			var got []declarationFinding
			for _, id := range closureCaptureIdentifiers {
				got = append(got, declarationReferenceFindings(t, report, paths[i], id, level, tc.name)...)
			}
			equalDeclarationFindings(t, level, got, tc.want)
		}
	}
}
func TestClosureParameterNamesWide(t *testing.T) {
	parsed := syntax.Parse([]byte("<?php $a=function($a,$b,$c,$d,$e,$f,$g,$h,$i) use($z,$i,$z):void {};"))
	var issues []AnalysisIssue
	appendScopedDeclarationIssues("wide.php", parsed, &issues)
	if len(issues) != 1 || issues[0].Message != closureCaptureDuplicate("i") {
		t.Fatalf("unexpected wide capture findings: %+v", issues)
	}
}

// Same complete set of declaration checks on the same tree, separate named
// and scoped traversals versus the new combined production traversal.
func BenchmarkNamedAndScopedDeclarationFusion(b *testing.B) {
	var source strings.Builder
	source.WriteString("<?php namespace Bench; interface Contract { public int $bad; } class Owner {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&source, "public function m%d(int $a, int $b):void { $f=function($a) use($a):void {}; }\n", i)
	}
	source.WriteString("public function m0():void {} }")
	parsed := syntax.Parse([]byte(source.String()))
	flags := declarationChecks{cases: true, parameters: true, properties: true, captures: true}
	separate := func(issues *[]AnalysisIssue) {
		appendNamedDeclarationIssues("bench.php", parsed, issues)
		appendScopedDeclarationChecks("bench.php", parsed, flags, issues)
	}
	fused := func(issues *[]AnalysisIssue) { appendScopedDeclarationIssues("bench.php", parsed, issues) }
	var a, c []AnalysisIssue
	separate(&a)
	fused(&c)
	order := func(x, y AnalysisIssue) int {
		if d := cmp.Compare(x.Line, y.Line); d != 0 {
			return d
		}
		return cmp.Compare(x.Message, y.Message)
	}
	slices.SortFunc(a, order)
	slices.SortFunc(c, order)
	if !slices.Equal(a, c) || len(a) != 82 {
		b.Fatalf("unequal reference outputs %d/%d", len(a), len(c))
	}
	for _, variant := range []struct {
		name string
		fn   func(*[]AnalysisIssue)
	}{{"Separate", separate}, {"Fused", fused}} {
		b.Run(variant.name, func(b *testing.B) {
			b.ReportAllocs()
			var issues []AnalysisIssue
			for b.Loop() {
				issues = issues[:0]
				variant.fn(&issues)
			}
			if len(issues) != len(a) {
				b.Fatal(len(issues))
			}
		})
	}
}
