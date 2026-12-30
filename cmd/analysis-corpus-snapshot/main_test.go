package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func TestBuildSnapshotMatchesEagerSemanticSnapshot(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"contract.php": `<?php
function acceptsInt(int $value): void {}
`,
		"caller.php": `<?php
acceptsInt('wrong');
`,
	}
	paths := make([]string, 0, len(files))
	for name, source := range files {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	got, err := buildSnapshot(root, paths, 2, 5, 0, 0, "", "", 0, "")
	if err != nil {
		t.Fatal(err)
	}

	parsed := make(map[string][]ast.Node, len(paths))
	contents := make(map[string][]byte, len(paths))
	parseResults := make(map[string]*syntax.ParseResult, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		nodes, result := syntax.ParseAndLower(content)
		if result == nil || len(result.Diagnostics) != 0 {
			t.Fatalf("fixture %s did not parse cleanly: %#v", path, result)
		}
		parsed[path] = nodes
		contents[path] = content
		parseResults[path] = result
	}
	eager, err := analyse.NewSemanticSnapshot(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string][]string, len(paths))
	level := 5
	for _, path := range eager.Files() {
		want[path] = []string{}
		ctx := eager.NewAnalysisContext()
		ctx.AnalysisLevel = &level
		ctx.Content = contents[path]
		ctx.Parsed = parseResults[path]
		issues := analyse.RunAnalysisRulesWithContext(path, parsed[path], ctx)
		for _, issue := range issues {
			want[path] = append(want[path], issue.Code+"|"+strconv.Itoa(issue.Line)+"|"+strconv.Itoa(issue.Column)+"|"+strconv.Itoa(issue.EndLine)+"|"+strconv.Itoa(issue.EndColumn)+"|"+issue.Message)
		}
		sort.Strings(want[path])
	}

	if !reflect.DeepEqual(got.Issues, want) {
		t.Fatalf("streaming issue set differs from eager snapshot:\n got: %#v\nwant: %#v", got.Issues, want)
	}
}

func TestBuildSnapshotAnalysisRangeReusesFullProjectIndex(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a-caller.php": `<?php
acceptsInt('wrong');
`,
		"z-contract.php": `<?php
function acceptsInt(int $value): void {}
`,
	}
	paths := make([]string, 0, len(files))
	for name, source := range files {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	got, err := buildSnapshot(root, paths, 1, 5, 0, 1, "", "", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	caller := filepath.Join(root, "a-caller.php")
	if len(got.Issues) != 1 {
		t.Fatalf("target range returned %d issue files, want 1: %#v", len(got.Issues), got.Issues)
	}
	issues, ok := got.Issues[caller]
	if !ok {
		t.Fatalf("target range did not analyze first sorted file %s: %#v", caller, got.Issues)
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "A.ARG.TYPE|") {
		t.Fatalf("target analysis did not resolve the declaration from the indexed non-target file: %#v", issues)
	}
}

func TestCorpusRowsUsePhysicalSourceAndPreserveMultiplicity(t *testing.T) {
	selected := map[string]struct{}{"source.php": {}, "consumer.php": {}, "empty.php": {}}
	ordinary := analyse.AnalysisIssue{Filename: "source.php", Code: "Level0.Language", Line: 2, Column: 1, EndLine: 2, EndColumn: 13, Message: "ordinary"}
	projected := ordinary
	projected.Line = 6
	projected.EndLine = 6
	projected.Message = "nested attribute | route"
	excluded := projected
	excluded.Filename = "index-only.php"
	consumer := ordinary
	consumer.Filename = "consumer.php"
	consumer.Line = 8
	ownSource, foreignSource := routeCorpusIssueRows("source.php", []analyse.AnalysisIssue{ordinary}, selected)
	ownConsumer, foreignConsumer := routeCorpusIssueRows("consumer.php", []analyse.AnalysisIssue{projected, consumer, projected, excluded}, selected)
	emptyOwn, emptyForeign := routeCorpusIssueRows("empty.php", nil, selected)
	for _, reverse := range []bool{false, true} {
		results := make(map[string][]string)
		if reverse {
			appendCorpusIssueRows(results, "consumer.php", ownConsumer, foreignConsumer)
			appendCorpusIssueRows(results, "source.php", ownSource, foreignSource)
		} else {
			appendCorpusIssueRows(results, "source.php", ownSource, foreignSource)
			appendCorpusIssueRows(results, "consumer.php", ownConsumer, foreignConsumer)
		}
		appendCorpusIssueRows(results, "empty.php", emptyOwn, emptyForeign)
		finalizeCorpusIssueRows(results, nil)
		want := map[string][]string{
			"source.php":   {formatCorpusIssue(ordinary), formatCorpusIssue(projected), formatCorpusIssue(projected)},
			"consumer.php": {formatCorpusIssue(consumer)},
			"empty.php":    {},
		}
		sort.Strings(want["source.php"])
		if !reflect.DeepEqual(results, want) {
			t.Fatalf("reverse=%v got %#v, want %#v", reverse, results, want)
		}
		finalizeCorpusIssueRows(results, map[string]struct{}{"source.php": {}})
		delete(want, "source.php")
		if !reflect.DeepEqual(results, want) {
			t.Fatalf("failed physical source retained contributions: got %#v, want %#v", results, want)
		}
	}
}

func TestCorpusIssueWireEncoding(t *testing.T) {
	for _, issue := range []analyse.AnalysisIssue{
		{Code: "A.X", Line: 1, Column: 3, EndLine: 1000000000, EndColumn: -2, Message: "x|µ\nline"},
		{Code: "", Message: ""},
		{Code: "Long", Line: -2147483648, Column: 2147483647, EndLine: 0, EndColumn: 1, Message: strings.Repeat("x", 4096)},
	} {
		want := fmt.Sprintf("%s|%d|%d|%d|%d|%s", issue.Code, issue.Line, issue.Column, issue.EndLine, issue.EndColumn, issue.Message)
		if got := formatCorpusIssue(issue); got != want {
			t.Fatalf("wire encoding differs: got %q want %q", got, want)
		}
	}
}

func TestCorpusMultisetDiff(t *testing.T) {
	for _, tc := range []struct{ a, b, want []string }{
		{[]string{"a", "a", "b", "c", "c"}, []string{"a", "c", "d"}, []string{"a", "b", "c"}},
		{[]string{"a", "a"}, []string{"a"}, []string{"a"}},
		{[]string{"a"}, []string{"a", "a"}, nil},
		{nil, []string{"a"}, nil},
		{[]string{"a", "b"}, nil, []string{"a", "b"}},
		{[]string{"a", "a", "b"}, []string{"a", "a", "b"}, nil},
	} {
		if got := multisetDiff(tc.a, tc.b); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("multisetDiff(%v, %v)=%#v, want %#v", tc.a, tc.b, got, tc.want)
		}
	}
	if got := diffSnapshots(&snapshot{Issues: map[string][]string{"p": {"a", "a"}}}, &snapshot{Issues: map[string][]string{"p": {"a"}}}, 0); got != 1 {
		t.Fatalf("duplicate-only difference was not detected: %d", got)
	}
}

var corpusIssueStringSink string
var corpusIssueRowsSink []string

func BenchmarkCorpusIssueEncoding(b *testing.B) {
	issue := analyse.AnalysisIssue{Code: "Level0.Language", Line: 225, Column: 11, EndLine: 226, EndColumn: 24, Message: "Trait cannot be declared as an attribute class."}
	b.Run("fmt-control", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			corpusIssueStringSink = fmt.Sprintf("%s|%d|%d|%d|%d|%s", issue.Code, issue.Line, issue.Column, issue.EndLine, issue.EndColumn, issue.Message)
		}
	})
	b.Run("builder", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			corpusIssueStringSink = formatCorpusIssue(issue)
		}
	})
}

func BenchmarkCorpusMultisetDiff(b *testing.B) {
	a, c := make([]string, 0, 2000), make([]string, 0, 2000)
	for i := 0; i < 1000; i++ {
		row := fmt.Sprintf("row-%04d", i)
		a = append(a, row, row)
		switch i {
		case 100:
			c = append(c, row)
		case 900:
			c = append(c, row, row, row)
		default:
			c = append(c, row, row)
		}
	}
	if got := multisetDiff(a, c); !reflect.DeepEqual(got, []string{"row-0100"}) {
		b.Fatalf("invalid duplicate-only benchmark input: %#v", got)
	}
	b.Run("count-map-control", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			counts := make(map[string]int, len(c))
			for _, row := range c {
				counts[row]++
			}
			var out []string
			for _, row := range a {
				if counts[row] == 0 {
					out = append(out, row)
				} else {
					counts[row]--
				}
			}
			corpusIssueRowsSink = out
		}
	})
	b.Run("linear-merge", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			corpusIssueRowsSink = multisetDiff(a, c)
		}
	})
}
