package main

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

type symbolInput struct {
	Input
	Page
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of a declaration name."`
}
type symbol struct {
	Kind      string `json:"kind"`
	Container string `json:"container,omitempty"`
	Name      string `json:"name"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Line      int    `json:"line"`
}

type symbolCollector struct {
	ctx       context.Context
	query     string
	items     []symbol
	enclosing []symbol
}

func isSymbolKind(k syntax.Kind) bool {
	switch k {
	case syntax.KindNamespaceDecl, syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindEnumDecl, syntax.KindTraitDecl, syntax.KindFunctionDecl, syntax.KindMethodDecl:
		return true
	}
	return false
}

func nodeSymbolName(n *syntax.RedNode) string {
	var name string
	n.ForEachChild(func(c *syntax.RedNode) bool {
		if syntax.IsNameKind(c.Kind()) {
			name = syntax.NameText(c)
			return false
		}
		return true
	})
	return name
}

func symbolEntry(n *syntax.RedNode, name string, enclosing []symbol) symbol {
	pos := n.Pos()
	entry := symbol{Kind: n.Kind().String(), Name: clip(name, 256), Start: pos.Offset, End: n.Span().End, Line: pos.Line}
	if len(enclosing) == 0 {
		return entry
	}
	parent := enclosing[len(enclosing)-1]
	entry.Container = parent.Name
	if n.Kind() == syntax.KindFunctionDecl {
		switch parent.Kind {
		case "ClassDecl", "InterfaceDecl", "TraitDecl", "EnumDecl":
			entry.Kind = "MethodDecl"
		}
	}
	return entry
}

func (c *symbolCollector) visit(n *syntax.RedNode) bool {
	if c.ctx.Err() != nil {
		return false
	}
	if !isSymbolKind(n.Kind()) {
		return true
	}
	name := nodeSymbolName(n)
	// Walk reuses its red wrapper. Keep only value copies for open scopes.
	for len(c.enclosing) > 0 && c.enclosing[len(c.enclosing)-1].End <= n.Offset {
		c.enclosing = c.enclosing[:len(c.enclosing)-1]
	}
	entry := symbolEntry(n, name, c.enclosing)
	c.enclosing = append(c.enclosing, entry)
	if name != "" && strings.Contains(strings.ToLower(name), c.query) {
		c.items = append(c.items, entry)
	}
	return true
}

func (w workspace) symbols(ctx context.Context, in symbolInput) (list[symbol], error) {
	src, err := w.read(in.Input)
	if err != nil {
		return list[symbol]{}, err
	}
	doc := syntax.ParseDocument(src)
	c := symbolCollector{ctx: ctx, query: strings.ToLower(in.Query)}
	syntax.Walk(doc.Root(), c.visit)
	if ctx.Err() != nil {
		return list[symbol]{}, ctx.Err()
	}
	return page(c.items, in.Page)
}

type functionInput struct {
	Input
	Offset        int  `json:"offset" jsonschema:"Zero-based UTF-8 byte offset within the declaration."`
	IncludeSource bool `json:"includeSource,omitempty" jsonschema:"Include up to 8192 bytes of PHP from the function keyword."`
}
type functionInfo struct {
	Name       string   `json:"name"`
	Start      int      `json:"start"`
	End        int      `json:"end"`
	Line       int      `json:"line"`
	Parameters []string `json:"parameters"`
	Statements int      `json:"statements"`
	Source     string   `json:"source,omitempty"`
	Truncated  bool     `json:"truncated"`
}

func (w workspace) function(_ context.Context, in functionInput) (functionInfo, error) {
	var out functionInfo
	src, err := w.read(in.Input)
	if err != nil {
		return out, err
	}
	if in.Offset < 0 || in.Offset >= len(src) || !utf8.RuneStart(src[in.Offset]) {
		return out, errors.New("offset must be a UTF-8 byte boundary inside the source")
	}
	fn := syntax.ParseDocument(src).FunctionAt(in.Offset)
	if fn == nil || fn.Name == "" {
		return out, errors.New("no named function or method here; use tusk_symbols to find offsets")
	}
	out.Name = clip(fn.Name, 256)
	out.Truncated = len(fn.Name) > 256
	out.Start, out.End, out.Line = fn.Pos.Offset, fn.EndPos.Offset, fn.Pos.Line
	out.Statements = len(fn.Body)
	out.Parameters = []string{}
	for _, p := range fn.Params {
		if len(out.Parameters) == 100 {
			out.Truncated = true
			break
		}
		if param, ok := p.(*ast.ParamNode); ok && param != nil {
			out.Parameters = append(out.Parameters, clip(param.Name, 256))
			out.Truncated = out.Truncated || len(param.Name) > 256
		}
	}
	if in.IncludeSource {
		out.Source = clip(string(src[out.Start:out.End]), 8192)
		out.Truncated = out.Truncated || out.End-out.Start > 8192
	}
	return out, nil
}

type editInput struct {
	Input
	Start       int    `json:"start" jsonschema:"Inclusive UTF-8 byte offset."`
	End         int    `json:"end" jsonschema:"Exclusive UTF-8 byte offset. Equal to start for insertion."`
	Replacement string `json:"replacement" jsonschema:"Replacement text. Empty deletes the range."`
}
type previewResult struct {
	Before list[finding] `json:"before"`
	After  list[finding] `json:"after"`
}

func (w workspace) preview(_ context.Context, in editInput) (previewResult, error) {
	var out previewResult
	src, err := w.read(in.Input)
	if err != nil {
		return out, err
	}
	valid := func(i int) bool { return i >= 0 && (i == len(src) || i < len(src) && utf8.RuneStart(src[i])) }
	if !valid(in.Start) || !valid(in.End) || in.Start > in.End {
		return out, errors.New("invalid UTF-8 edit range")
	}
	if len(in.Replacement) > maxBytes-len(src)+(in.End-in.Start) {
		return out, errors.New("edited source exceeds 1 MiB")
	}
	d := syntax.ParseDocument(src)
	next, err := d.Edit(syntax.Span{Start: in.Start, End: in.End}, []byte(in.Replacement))
	if err != nil {
		return out, err
	}
	out.Before, _ = findings(d.Root().File, syntaxIssues(d.Diagnostics()), Page{})
	out.After, _ = findings(next.Root().File, syntaxIssues(next.Diagnostics()), Page{})
	return out, nil
}
