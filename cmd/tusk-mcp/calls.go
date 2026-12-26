package main

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/syntax"
)

// Store call sites rather than declarations. Two calls on one line have
// distinct spans and can be navigated independently.
type callSite struct {
	Caller string `json:"caller"`
	Callee string `json:"callee"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

// Clip only the returned copy, never the keys used to traverse the graph.
func (s callSite) display() callSite {
	s.Caller = clip(s.Caller, 512)
	s.Callee = clip(s.Callee, 512)
	return s
}

type callGraph struct {
	incoming, outgoing map[string][]callSite
}

func callable(u analyse.NameUse) bool {
	return u.Resolved != "" && (u.Kind == "function" || u.Kind == "method" && u.Owner != "" && !strings.HasPrefix(u.Written, "$"))
}

type callScope struct {
	name string
	end  int
}

type callCollector struct {
	byEnd map[int]analyse.NameUse
	stack []callScope
	sites []callSite
}

func (c *callCollector) visit(n *syntax.RedNode) bool {
	c.popEnded(n.Offset)
	switch n.Kind() {
	case syntax.KindClosureExpr, syntax.KindArrowFunctionExpr, syntax.KindAnonymousClass:
		// Deferred code has no reliable named caller.
		return false
	case syntax.KindFunctionDecl, syntax.KindMethodDecl:
		return c.enterDecl(n)
	case syntax.KindCallExpr:
		c.recordCall(n)
	}
	return true
}

func (c *callCollector) popEnded(offset int) {
	for len(c.stack) > 0 && c.stack[len(c.stack)-1].end <= offset {
		c.stack = c.stack[:len(c.stack)-1]
	}
}

func (c *callCollector) enterDecl(n *syntax.RedNode) bool {
	name := n.FirstChildOfKind(syntax.KindUnqualifiedName)
	if name == nil {
		return false
	}
	decl := c.byEnd[name.Span().End]
	if !decl.Declaration {
		return false
	}
	c.stack = append(c.stack, callScope{qualified(decl), n.Span().End})
	return true
}

func (c *callCollector) recordCall(n *syntax.RedNode) {
	callee := syntax.CallCallee(n)
	if callee == nil {
		return
	}
	u, ok := c.byEnd[callee.Span().End]
	if !ok || u.Declaration || u.Span.Start < callee.Offset {
		return
	}
	caller := ""
	if len(c.stack) > 0 {
		caller = c.stack[len(c.stack)-1].name
	}
	c.sites = append(c.sites, callSite{Caller: caller, Callee: qualified(u), Path: u.URI, Line: u.StartLine + 1, Start: u.Span.Start, End: u.Span.End})
}

// Join the binder's leaf spans to real call expressions. Taking a first-class
// callable, importing a function or mentioning a symbol is not a call.
func collectCalls(root *syntax.RedNode, uses []analyse.NameUse) []callSite {
	byEnd := make(map[int]analyse.NameUse)
	for _, u := range uses {
		if callable(u) {
			byEnd[u.Span.End] = u
		}
	}
	if len(byEnd) == 0 {
		return nil
	}
	c := callCollector{byEnd: byEnd}
	syntax.Walk(root, c.visit)
	sort.Slice(c.sites, func(i, j int) bool { return c.sites[i].Start < c.sites[j].Start })
	return c.sites
}

func (p *project) callIndex() *callGraph {
	if p.calls != nil {
		return p.calls
	}
	g := &callGraph{incoming: make(map[string][]callSite), outgoing: make(map[string][]callSite)}
	paths := make([]string, 0, len(p.sites))
	for path := range p.sites {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		for _, site := range p.sites[path] {
			from, to := strings.ToLower(site.Caller), strings.ToLower(site.Callee)
			g.incoming[to] = append(g.incoming[to], site)
			if from != "" {
				g.outgoing[from] = append(g.outgoing[from], site)
			}
		}
	}
	p.calls = g
	return g
}

// The graph is immutable after publication, so traversal can proceed without
// blocking a later refresh.
func (w workspace) callTarget(ctx context.Context, in cursor) (*callGraph, string, error) {
	w.project.mu.Lock()
	defer w.project.mu.Unlock()
	needle, err := w.resolveCursor(ctx, in)
	if err != nil {
		return nil, "", err
	}
	if !callable(needle) {
		return nil, "", errors.New("choose a bound function or method identifier")
	}
	return w.project.callIndex(), strings.ToLower(qualified(needle)), nil
}

type callsInput struct {
	cursor
	Direction string `json:"direction,omitempty" jsonschema:"callers (default) or callees."`
}

func (w workspace) calls(ctx context.Context, in callsInput) (list[callSite], error) {
	if in.Direction != "" && in.Direction != "callers" && in.Direction != "callees" {
		return list[callSite]{}, errors.New("direction must be callers or callees")
	}
	g, key, err := w.callTarget(ctx, in.cursor)
	if err != nil {
		return list[callSite]{}, err
	}
	sites := g.incoming[key]
	if in.Direction == "callees" {
		sites = g.outgoing[key]
	}
	result, err := page(sites, in.Page)
	for i := range result.Items {
		result.Items[i] = result.Items[i].display()
	}
	return result, err
}

type impactInput struct {
	cursor
	Depth int `json:"depth,omitempty" jsonschema:"Maximum caller distance from 1 to 10. Default 3."`
}
type affected struct {
	Depth int `json:"depth"`
	callSite
}

func (w workspace) impact(ctx context.Context, in impactInput) (list[affected], error) {
	if in.Depth == 0 {
		in.Depth = 3
	}
	if in.Depth < 1 || in.Depth > 10 {
		return list[affected]{}, errors.New("depth must be 1 to 10")
	}
	g, key, err := w.callTarget(ctx, in.cursor)
	if err != nil {
		return list[affected]{}, err
	}
	hits, err := collectImpact(ctx, g, key, in.Depth)
	if err != nil {
		return list[affected]{}, err
	}
	result, err := page(hits, in.Page)
	for i := range result.Items {
		result.Items[i].callSite = result.Items[i].display()
	}
	return result, err
}

func collectImpact(ctx context.Context, g *callGraph, key string, maxDepth int) ([]affected, error) {
	// Breadth-first order gives one shortest witness per caller and terminates
	// on recursive cycles. File-scope calls are terminal, one per path.
	seen := map[string]bool{key: true}
	frontier := []string{key}
	var hits []affected
	for depth := 1; depth <= maxDepth && len(frontier) > 0; depth++ {
		var next []string
		for _, callee := range frontier {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			expandImpactCallee(g, callee, depth, seen, &hits, &next)
		}
		frontier = next
	}
	return hits, nil
}

func expandImpactCallee(g *callGraph, callee string, depth int, seen map[string]bool, hits *[]affected, next *[]string) {
	for _, site := range g.incoming[callee] {
		from := strings.ToLower(site.Caller)
		if from == "" {
			from = "\x00" + site.Path
		}
		if seen[from] {
			continue
		}
		seen[from] = true
		*hits = append(*hits, affected{depth, site})
		if site.Caller != "" {
			*next = append(*next, from)
		}
	}
}
