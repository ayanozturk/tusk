package main

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/diag"
	"github.com/ayanozturk/tusk/sharedcache"
	"github.com/ayanozturk/tusk/style"
	"github.com/ayanozturk/tusk/syntax"
)

type checkInput struct {
	Input
	Page
	Level      *int `json:"level,omitempty" jsonschema:"Analysis level 0 through 10. Default 5."`
	Style      bool `json:"style,omitempty" jsonschema:"Run all registered style checks as well."`
	Project    bool `json:"project,omitempty" jsonschema:"Resolve project declarations for a relative path. Requires -root."`
	SyntaxOnly bool `json:"syntaxOnly,omitempty" jsonschema:"Skip analysis and style checks."`
}

type finding struct {
	Source   string `json:"source"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

func syntaxIssues(ds []syntax.Diagnostic) []diag.Diagnostic {
	out := make([]diag.Diagnostic, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.AsDiagnostic("", "syntax"))
	}
	return out
}

func findings(file *syntax.File, ds []diag.Diagnostic, p Page) (list[finding], error) {
	diag.Sort(ds)
	selected, err := page(ds, p)
	if err != nil {
		return list[finding]{}, err
	}
	result := list[finding]{Total: selected.Total, Items: make([]finding, 0, len(selected.Items))}
	for _, d := range selected.Items {
		offset := min(max(0, d.Span.Start), len(file.Source))
		line := sort.Search(len(file.Lines), func(i int) bool { return file.Lines[i] > offset })
		col := 1 + utf8.RuneCount(file.Source[file.Lines[line-1]:offset])
		result.Items = append(result.Items, finding{Source: d.Source, Code: d.Code, Severity: string(d.Severity), Message: clip(d.Message, 1024), Line: line, Column: col, Start: offset, End: min(max(offset, d.Span.End), len(file.Source))})
	}
	return result, nil
}

func (w workspace) diagnostics(ctx context.Context, in checkInput) (list[finding], error) {
	var empty list[finding]
	level := 5
	if in.Level != nil {
		level = *in.Level
	}
	if level < 0 || level > 10 {
		return empty, errors.New("level must be between 0 and 10")
	}
	if in.Project {
		if w.project == nil || in.Source != nil || in.Path == "" || in.SyntaxOnly {
			return empty, errors.New("project analysis requires -root, path and syntaxOnly=false")
		}
		in.Path = filepath.ToSlash(in.Path)
		return w.projectDiagnostics(ctx, in, level)
	}
	src, err := w.read(in.Input)
	if err != nil {
		return empty, err
	}
	return checkSource(ctx, in, src, nil, level)
}

func checkSource(ctx context.Context, in checkInput, src []byte, resolver analyse.SymbolResolver, level int) (list[finding], error) {
	var empty list[finding]
	res := syntax.ParseWithContext(ctx, src, syntax.ParseOptions{})
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	return findings(res.File, collectIssues(in, src, resolver, level, res), in.Page)
}
func collectIssues(in checkInput, src []byte, resolver analyse.SymbolResolver, level int, res *syntax.ParseResult) []diag.Diagnostic {
	issues := syntaxIssues(res.Diagnostics)
	if !in.SyntaxOnly {
		name := in.Path
		if name == "" {
			name = "inline.php"
		}
		nodes := syntax.LowerAST(res)
		ac := &analyse.AnalysisContext{Content: src, Parsed: res, AnalysisLevel: &level}
		if resolver != nil {
			ac.Resolver = resolver
		}
		issues = appendLocalAnalysisDiagnostics(issues, name, src, analyse.RunAnalysisRulesWithContext(name, nodes, ac))
		if in.Style {
			defer sharedcache.DeleteCachedLines(src)
			for _, i := range style.RunSelectedRules(name, src, nodes, []string{"all"}) {
				issues = append(issues, i.AsDiagnostic(src, "style"))
			}
		}
	}
	return issues
}

// The MCP finding schema describes one source at a time and has no
// filename field. Never interpret another file's rune positions against
// the requested source. Genuine duplicate local findings remain distinct.
func appendLocalAnalysisDiagnostics(dst []diag.Diagnostic, name string, src []byte, values []analyse.AnalysisIssue) []diag.Diagnostic {
	for _, issue := range values {
		if issue.Filename == name {
			dst = append(dst, issue.AsDiagnostic(src, "analysis"))
		}
	}
	return dst
}

type ruleInput struct {
	Fixable bool `json:"fixable,omitempty" jsonschema:"Only rules supported by tusk_fix."`
	Page
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive text in a code or category."`
}
type rule struct {
	Fixable        bool   `json:"fixable,omitempty"`
	Code           string `json:"code"`
	Kind           string `json:"kind"`
	Category       string `json:"category,omitempty"`
	Level          *int   `json:"level,omitempty"`
	DefaultEnabled *bool  `json:"defaultEnabled,omitempty"`
}

func rules(_ context.Context, in ruleInput) (list[rule], error) {
	var items []rule
	query := strings.ToLower(in.Query)
	for _, m := range analyse.ListRegisteredAnalysisRuleMetadata() {
		if !in.Fixable && strings.Contains(strings.ToLower(m.Code+" "+m.Category), query) {
			items = append(items, rule{Code: m.Code, Kind: "analysis", Category: m.Category, Level: &m.Level, DefaultEnabled: &m.DefaultEnabled})
		}
	}
	for _, code := range style.ListRegisteredRuleCodes() {
		if (!in.Fixable || fixable(code)) && strings.Contains(strings.ToLower(code), query) {
			items = append(items, rule{Code: code, Kind: "style", Fixable: fixable(code)})
		}
	}
	return page(items, in.Page)
}
