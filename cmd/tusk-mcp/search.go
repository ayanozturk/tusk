package main

import (
	"context"
	"errors"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
)

type searchInput struct {
	Page
	Query          string   `json:"query,omitempty" jsonschema:"Substring of a qualified name."`
	Kind           string   `json:"kind,omitempty" jsonschema:"class, interface, enum, trait, function or method."`
	Implements     string   `json:"implements,omitempty" jsonschema:"Qualified interface name. Includes inherited implementations."`
	Extends        string   `json:"extends,omitempty" jsonschema:"Qualified ancestor name. Includes indirect descendants."`
	ParameterType  string   `json:"parameterType,omitempty" jsonschema:"At least one parameter matches this indexed type exactly."`
	ParameterTypes []string `json:"parameterTypes,omitempty" jsonschema:"Exact ordered parameter types. An empty array selects zero parameters."`
	ReturnType     string   `json:"returnType,omitempty" jsonschema:"Exact indexed return type."`
}

type searchHit struct {
	location
	ParameterTypes []string `json:"parameterTypes,omitempty"`
	ParameterCount *int     `json:"parameterCount,omitempty"`
	ReturnType     string   `json:"returnType,omitempty"`
}

func searchName(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "\\"))
}

// Walk reverse edges once per search. The visited set also bounds malformed
// cyclic hierarchies in incomplete projects.
func descendants(edges map[string][]string, roots []string) map[string]bool {
	seen := make(map[string]bool)
	for len(roots) > 0 {
		name := roots[0]
		roots = roots[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		roots = append(roots, edges[name]...)
	}
	return seen
}

func buildExtendsEdges(idx *analyse.ProjectIndex) map[string][]string {
	edges := make(map[string][]string)
	for _, c := range idx.Classes {
		for _, base := range c.Extends {
			key := searchName(base)
			edges[key] = append(edges[key], searchName(c.Name))
		}
	}
	return edges
}

func implementorRoots(idx *analyse.ProjectIndex, interfaces map[string]bool) []string {
	var roots []string
	for _, c := range idx.Classes {
		for _, iface := range c.Implements {
			if interfaces[searchName(iface)] {
				roots = append(roots, searchName(c.Name))
				break
			}
		}
	}
	return roots
}

func hierarchy(idx *analyse.ProjectIndex, in searchInput) (map[string]bool, map[string]bool) {
	if in.Extends == "" && in.Implements == "" {
		return nil, nil
	}
	edges := buildExtendsEdges(idx)
	var children, implementors map[string]bool
	if in.Extends != "" {
		base := searchName(in.Extends)
		children = descendants(edges, []string{base})
		delete(children, base)
	}
	if in.Implements != "" {
		interfaces := descendants(edges, []string{searchName(in.Implements)})
		implementors = descendants(edges, implementorRoots(idx, interfaces))
	}
	return children, implementors
}

func (in searchInput) signature(params []analyse.ResolvedParam, result string) bool {
	if in.ReturnType != "" && searchName(result) != in.ReturnType {
		return false
	}
	if in.ParameterTypes != nil && len(params) != len(in.ParameterTypes) {
		return false
	}
	found := in.ParameterType == ""
	for i, p := range params {
		if in.ParameterTypes != nil && searchName(p.Type) != in.ParameterTypes[i] {
			return false
		}
		if !found && searchName(p.Type) == in.ParameterType {
			found = true
		}
	}
	return found
}

func normalizeSearchInput(in searchInput) (searchInput, error) {
	switch in.Kind {
	case "", "class", "interface", "enum", "trait", "function", "method":
	default:
		return in, errors.New("unsupported declaration kind")
	}
	if in.Limit == 0 {
		in.Limit = 30
	}
	if in.Skip < 0 || in.Limit < 1 || in.Limit > 100 {
		return in, errors.New("use nonnegative skip and limit between 1 and 100")
	}
	// Normalize inputs once before walking the declaration index. Preserve the
	// distinction between an omitted parameter list and an empty signature.
	in.ParameterType = searchName(in.ParameterType)
	in.ReturnType = searchName(in.ReturnType)
	if in.ParameterTypes != nil {
		types := make([]string, len(in.ParameterTypes))
		for i, t := range in.ParameterTypes {
			types[i] = searchName(t)
		}
		in.ParameterTypes = types
	}
	return in, nil
}

type searchFilter struct {
	in           searchInput
	idx          *analyse.ProjectIndex
	children     map[string]bool
	implementors map[string]bool
	query        string
	hasSignature bool
}

func (f searchFilter) hasHierarchy() bool {
	return f.children != nil || f.implementors != nil
}

func (f searchFilter) matchName(u analyse.NameUse, name string) bool {
	if f.in.Kind != "" && f.in.Kind != u.Kind {
		return false
	}
	return strings.Contains(name, f.query)
}

func (f searchFilter) matchOwner(u analyse.NameUse) bool {
	owner := u.Resolved
	switch u.Kind {
	case "class", "interface", "enum", "trait":
		if f.hasSignature {
			return false
		}
	case "method":
		if !callable(u) || (f.in.Kind == "" && !f.hasSignature && f.hasHierarchy()) {
			return false
		}
		owner = u.Owner
	case "function":
		if f.hasHierarchy() {
			return false
		}
	default:
		return false
	}
	key := searchName(owner)
	if f.children != nil && !f.children[key] {
		return false
	}
	return f.implementors == nil || f.implementors[key]
}

func (f searchFilter) resolveCallable(u analyse.NameUse) ([]analyse.ResolvedParam, string, bool) {
	var params []analyse.ResolvedParam
	var result string
	switch u.Kind {
	case "method":
		m, ok := f.idx.ResolveOwnMethod(u.Owner, u.Written)
		if !ok || m.Declaration.File != u.URI {
			return nil, "", false
		}
		params, result = m.Params, m.ReturnType
	case "function":
		fn, ok := f.idx.ResolveFunction(u.Resolved)
		if !ok || fn.Declaration.File != u.URI {
			return nil, "", false
		}
		params, result = fn.Params, fn.ReturnType
	}
	if f.hasSignature && !f.in.signature(params, result) {
		return nil, "", false
	}
	return params, result, true
}

func buildSearchHit(u analyse.NameUse, params []analyse.ResolvedParam, result string) searchHit {
	loc, _ := locations([]analyse.NameUse{u}, Page{Limit: 1})
	hit := searchHit{location: loc.Items[0], ReturnType: clip(result, 512)}
	if callable(u) {
		hit.ParameterCount = new(len(params))
		for _, param := range params[:min(16, len(params))] {
			hit.ParameterTypes = append(hit.ParameterTypes, clip(param.Type, 256))
		}
	}
	return hit
}

func (f searchFilter) collect(ctx context.Context, decls []analyse.NameUse, names []string) (list[searchHit], error) {
	out := list[searchHit]{Items: []searchHit{}}
	for i, u := range decls {
		if err := ctx.Err(); err != nil {
			return list[searchHit]{}, err
		}
		if !f.matchName(u, names[i]) || !f.matchOwner(u) {
			continue
		}
		params, result, ok := f.resolveCallable(u)
		if !ok {
			continue
		}
		out.Total++
		if out.Total > f.in.Skip && len(out.Items) < f.in.Limit {
			out.Items = append(out.Items, buildSearchHit(u, params, result))
		}
	}
	return out, nil
}

func (w workspace) search(ctx context.Context, in searchInput) (list[searchHit], error) {
	out := list[searchHit]{Items: []searchHit{}}
	in, err := normalizeSearchInput(in)
	if err != nil {
		return out, err
	}
	p := w.project
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := w.current(ctx)
	if err != nil {
		return out, err
	}
	if err = p.refresh(ctx, s); err != nil {
		return out, err
	}
	idx, err := p.semanticIndex(ctx, s)
	if err != nil {
		return out, err
	}
	children, implementors := hierarchy(idx, in)
	f := searchFilter{
		in:           in,
		idx:          idx,
		children:     children,
		implementors: implementors,
		query:        searchName(in.Query),
		hasSignature: in.ParameterTypes != nil || in.ParameterType != "" || in.ReturnType != "",
	}
	return f.collect(ctx, p.declarations, p.names)
}
