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

func hierarchy(idx *analyse.ProjectIndex, in searchInput) (map[string]bool, map[string]bool) {
	if in.Extends == "" && in.Implements == "" {
		return nil, nil
	}
	edges := make(map[string][]string)
	for _, c := range idx.Classes {
		for _, base := range c.Extends {
			key := searchName(base)
			edges[key] = append(edges[key], searchName(c.Name))
		}
	}
	var children, implementors map[string]bool
	if in.Extends != "" {
		base := searchName(in.Extends)
		children = descendants(edges, []string{base})
		delete(children, base)
	}
	if in.Implements != "" {
		interfaces := descendants(edges, []string{searchName(in.Implements)})
		var roots []string
		for _, c := range idx.Classes {
			for _, iface := range c.Implements {
				if interfaces[searchName(iface)] {
					roots = append(roots, searchName(c.Name))
					break
				}
			}
		}
		implementors = descendants(edges, roots)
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

func (w workspace) search(ctx context.Context, in searchInput) (list[searchHit], error) {
	out := list[searchHit]{Items: []searchHit{}}
	switch in.Kind {
	case "", "class", "interface", "enum", "trait", "function", "method":
	default:
		return out, errors.New("unsupported declaration kind")
	}
	if in.Limit == 0 {
		in.Limit = 30
	}
	if in.Skip < 0 || in.Limit < 1 || in.Limit > 100 {
		return out, errors.New("use nonnegative skip and limit between 1 and 100")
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
	query := searchName(in.Query)
	signature := in.ParameterTypes != nil || in.ParameterType != "" || in.ReturnType != ""
	for i, u := range p.declarations {
		if err := ctx.Err(); err != nil {
			return list[searchHit]{}, err
		}
		if in.Kind != "" && in.Kind != u.Kind || !strings.Contains(p.names[i], query) {
			continue
		}
		owner := u.Resolved
		switch u.Kind {
		case "class", "interface", "enum", "trait":
			if signature {
				continue
			}
		case "method":
			if !callable(u) || in.Kind == "" && !signature && (children != nil || implementors != nil) {
				continue
			}
			owner = u.Owner
		case "function":
			if children != nil || implementors != nil {
				continue
			}
		default:
			continue
		}
		if children != nil && !children[searchName(owner)] || implementors != nil && !implementors[searchName(owner)] {
			continue
		}
		var params []analyse.ResolvedParam
		var result string
		switch u.Kind {
		case "method":
			m, ok := idx.ResolveOwnMethod(u.Owner, u.Written)
			if !ok || m.Declaration.File != u.URI {
				continue
			}
			params, result = m.Params, m.ReturnType
		case "function":
			f, ok := idx.ResolveFunction(u.Resolved)
			if !ok || f.Declaration.File != u.URI {
				continue
			}
			params, result = f.Params, f.ReturnType
		}
		if signature && !in.signature(params, result) {
			continue
		}
		out.Total++
		if out.Total <= in.Skip || len(out.Items) >= in.Limit {
			continue
		}
		loc, _ := locations([]analyse.NameUse{u}, Page{Limit: 1})
		hit := searchHit{location: loc.Items[0], ReturnType: clip(result, 512)}
		if callable(u) {
			hit.ParameterCount = new(len(params))
			for _, param := range params[:min(16, len(params))] {
				hit.ParameterTypes = append(hit.ParameterTypes, clip(param.Type, 256))
			}
		}
		out.Items = append(out.Items, hit)
	}
	return out, nil
}
