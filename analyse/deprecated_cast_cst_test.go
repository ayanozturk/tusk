package analyse

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func readDeprecatedCastFixture(t testing.TB, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../testdata/phpstan-rules/audit/deprecated-cast-" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var source string
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	return []byte(source)
}

func TestDeprecatedCastVersionAndLocations(t *testing.T) {
	src := readDeprecatedCastFixture(t, "spellings")
	nodes, parsed := syntax.ParseAndLower(src)
	if len(parsed.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", parsed.Diagnostics)
	}
	if syntax.Print(parsed.File.Root) != string(src) {
		t.Fatal("mixed-case casts failed lossless print")
	}
	snap, err := NewSemanticSnapshot(map[string][]ast.Node{"proof.php": nodes}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version      string
		wantFindings bool
	}{
		{"", false},
		{"8.2", false},
		{"8.3", false},
		{"8.4", false},
		{"8.5", true},
		{"8.5.1", true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			ctx := snap.NewAnalysisContext()
			ctx.Content, ctx.Parsed, ctx.PHPVersion = src, parsed, tc.version
			findings := deprecatedCastFindings(RunAnalysisRulesWithContext("proof.php", nodes, ctx))
			assertDeprecatedCastFindings(t, findings, tc.wantFindings)
		})
	}
}

func deprecatedCastFindings(issues []AnalysisIssue) []AnalysisIssue {
	var got []AnalysisIssue
	for _, i := range issues {
		if i.Code == level0LanguageCode && strings.Contains(i.Message, "cast is deprecated in PHP 8.5.") {
			got = append(got, i)
		}
	}
	return got
}

func assertDeprecatedCastFindings(t *testing.T, got []AnalysisIssue, wantFindings bool) {
	t.Helper()
	if !wantFindings {
		if len(got) != 0 {
			t.Fatalf("unexpected diagnostic: %+v", got)
		}
		return
	}
	want := []struct {
		line    int
		message string
	}{
		{3, "Non-standard (integer) cast is deprecated in PHP 8.5. Use (int) instead."},
		{4, "Non-standard (boolean) cast is deprecated in PHP 8.5. Use (bool) instead."},
		{5, "Non-standard (double) cast is deprecated in PHP 8.5. Use (float) instead."},
		{7, "Non-standard (binary) cast is deprecated in PHP 8.5. Use (string) instead."},
	}
	if len(got) != len(want) {
		t.Fatalf("diagnostics: %+v", got)
	}
	for i, issue := range got {
		if issue.Line != want[i].line || issue.Message != want[i].message {
			t.Errorf("diagnostic %d: %+v", i, issue)
		}
	}
}

func TestDeprecatedCastControls(t *testing.T) {
	for _, name := range []string{"clean", "trait"} {
		t.Run(name, func(t *testing.T) {
			res := syntax.Parse(readDeprecatedCastFixture(t, name))
			if len(res.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", res.Diagnostics)
			}
			var findings []AnalysisIssue
			appendDeprecatedCastIssues("proof.php", res, "8.5", &findings)
			if len(findings) != 0 {
				t.Fatalf("unexpected findings: %+v", findings)
			}
		})
	}
}

func BenchmarkDeprecatedCastClean(b *testing.B) {
	res := syntax.Parse(readDeprecatedCastFixture(b, "clean"))
	for _, v := range []string{"8.3", "8.5", "8.5-unfiltered"} {
		b.Run(v, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var findings []AnalysisIssue
				if v == "8.5-unfiltered" {
					walkDeprecatedCastIssues("proof.php", res, &findings)
				} else {
					appendDeprecatedCastIssues("proof.php", res, v, &findings)
				}
			}
		})
	}
}

func TestDeprecatedCastPrefilter(t *testing.T) {
	for _, source := range []string{"(integer) $v", "(BoOlEaN) $v", "( double ) 1", "(\t\r\nbinary) 'x'", "(/* retained */ integer) $v", "(# trivia\ninteger) $v"} {
		if !mightContainDeprecatedCast([]byte(source)) {
			t.Errorf("missed candidate: %q", source)
		}
	}
	for _, source := range []string{"(int) $v", "(bool) $v", "(float) 1", "(string) 'x'", "foo(bar())", ""} {
		if mightContainDeprecatedCast([]byte(source)) {
			t.Errorf("unexpected candidate: %q", source)
		}
	}
}
