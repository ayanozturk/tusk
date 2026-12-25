package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
)

type contextInput struct {
	Path   string `json:"path" jsonschema:"Relative indexed PHP path."`
	Offset int    `json:"offset" jsonschema:"Zero-based UTF-8 byte offset in a bound symbol."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum items per section, default 3, maximum 10."`
}

type contextResult struct {
	ReturnType  string         `json:"returnType,omitempty"`
	Symbol      location       `json:"symbol"`
	Definitions list[location] `json:"definitions"`
	References  list[location] `json:"references"`
	Callers     list[callSite] `json:"callers"`
	Callees     list[callSite] `json:"callees"`
	Type        typeResult     `json:"typeAtCursor"`
	Diagnostics list[finding]  `json:"diagnostics"`
	Truncated   bool           `json:"truncated"`
}

// Copy graph results while holding the lock. The source and semantic index
// remain immutable, so type inference and diagnostics can run after unlock.
func (w workspace) contextSnapshot(ctx context.Context, in contextInput, out *contextResult) ([]byte, *analyse.ProjectIndex, error) {
	p := w.project
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := w.current(ctx)
	if err != nil {
		return nil, nil, err
	}
	u, err := p.resolveIn(ctx, s, cursor{Path: in.Path, Offset: in.Offset})
	if err != nil {
		return nil, nil, err
	}
	pg := Page{Limit: in.Limit}
	symbol, _ := locations([]analyse.NameUse{u}, pg)
	out.Symbol = symbol.Items[0]
	out.Definitions, _ = locations(p.matching(u, true), pg)
	out.References, _ = locations(p.matching(u, false), pg)
	var from, to []callSite
	if callable(u) {
		g := p.callIndex()
		key := strings.ToLower(qualified(u))
		from, to = g.incoming[key], g.outgoing[key]
	}
	sites := func(items []callSite) list[callSite] {
		result, _ := page(items, pg)
		for i, v := range result.Items {
			result.Items[i] = v.display()
		}
		return result
	}
	out.Callers, out.Callees = sites(from), sites(to)
	idx, err := p.semanticIndex(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	if callable(u) && out.Definitions.Total <= 1 {
		if u.Kind == "method" {
			if m, ok := idx.ResolveMethod(u.Owner, u.Written); ok {
				out.ReturnType = clip(m.ReturnType, 1024)
			}
		} else if f, ok := idx.ResolveFunction(u.Resolved); ok {
			out.ReturnType = clip(f.ReturnType, 1024)
		}
	}
	return s.files[in.Path], idx, nil
}

func (w workspace) symbolContext(ctx context.Context, in contextInput) (contextResult, error) {
	var out contextResult
	if in.Limit == 0 {
		in.Limit = 3
	}
	if in.Limit < 1 || in.Limit > 10 {
		return out, errors.New("limit must be between 1 and 10")
	}
	in.Path = filepath.ToSlash(in.Path)
	src, idx, err := w.contextSnapshot(ctx, in, &out)
	if err != nil {
		return out, err
	}
	file := Input{Path: in.Path}
	out.Type, err = inferAt(ctx, typeInput{Input: file, Offset: in.Offset, Project: true}, src, idx)
	if err != nil {
		return out, err
	}
	out.Diagnostics, err = w.project.diagnosticsAt(ctx, checkInput{Input: file, Project: true, Page: Page{Limit: in.Limit}}, 5, src, idx)
	if err != nil {
		return out, err
	}
	return out.bounded()
}

const maxContextBytes = 16 << 10

// Keep a prefix of each section and exact totals. Include escaped JSON bytes
// in the budget. Never shorten a path that a client may use for navigation.
func (out contextResult) bounded() (contextResult, error) {
	for n := 10; n >= 0; n-- {
		out.Truncated = trimSection(&out.Definitions, n) || out.Truncated
		out.Truncated = trimSection(&out.References, n) || out.Truncated
		out.Truncated = trimSection(&out.Callers, n) || out.Truncated
		out.Truncated = trimSection(&out.Callees, n) || out.Truncated
		out.Truncated = trimSection(&out.Diagnostics, n) || out.Truncated
		data, err := json.Marshal(out)
		if err != nil {
			return contextResult{}, err
		}
		if len(data) <= maxContextBytes {
			return out, nil
		}
	}
	return contextResult{}, errors.New("symbol exceeds context budget; use individual navigation tools")
}
func trimSection[T any](s *list[T], n int) bool {
	s.Items = s.Items[:min(n, len(s.Items))]
	return len(s.Items) < s.Total
}
