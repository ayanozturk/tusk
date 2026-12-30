package analyse

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/ayanozturk/tusk/syntax"
)

// Source-owned projection metadata retains no syntax or AST nodes. It is
// deliberately independent of ordinary symbol resolution: trait aliases and
// selected method bodies have different semantics from inherited lookups.
// Future streaming contributions can retain these records and invalidate them
// per source file. This first slice is opt-in; no diagnostics use it yet.
type traitProjectionDecl struct {
	Name        string
	Kind        syntax.Kind
	Declaration SourceLocation
	Methods     []traitProjectionMethod
	Uses        []traitProjectionUse
}

type traitProjectionMethod struct {
	Owner       string
	Name        string
	Declaration SourceLocation
	HasBody     bool
}

type traitProjectionUse struct {
	Declaration SourceLocation
	Traits      []string
	Adaptations []traitProjectionAdaptation
}

type traitProjectionAdaptation struct {
	Trait     string
	Method    string
	Alias     string
	InsteadOf []string
}

type traitMethodContext struct {
	Source       traitProjectionMethod
	Consumer     string
	ConsumerSite SourceLocation
	// Route distinguishes duplicate diamond paths, but is shared by aliases
	// of one active source method on the same route.
	Route string
}

func projectionLocation(filename string, n *syntax.RedNode) SourceLocation {
	return SourceLocation{File: filename, Start: n.Pos(), End: n.EndPos()}
}

func projectionName(namespace, raw string) string {
	if namespace == "" {
		return raw
	}
	return namespace + `\` + raw
}

func projectionHasSpelling(source []byte, word string) bool {
	b := []byte(word)
	if bytes.Contains(source, b) {
		return true
	}
	first := word[0]
	for i := 0; i+len(b) <= len(source); i++ {
		if (source[i] == first || source[i] == first-32) && bytes.EqualFold(source[i:i+len(b)], b) {
			return true
		}
	}
	return false
}

// collectTraitProjectionDecls reads only declarations, direct member methods
// and use groups. Method bodies are not lowered or retained. Namespace import
// maps are sequential and isolated across namespace declarations.
func collectTraitProjectionDecls(filename string, res *syntax.ParseResult) []traitProjectionDecl {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 {
		return nil
	}
	if !projectionHasSpelling(res.File.Source, "trait") && !projectionHasSpelling(res.File.Source, "use") {
		return nil
	}
	var decls []traitProjectionDecl
	var walk func(*syntax.GreenNode, int, string, map[string]string)
	walk = func(g *syntax.GreenNode, offset int, namespace string, aliases map[string]string) {
		for _, child := range g.Children() {
			if child == nil {
				continue
			}
			start := offset
			offset += child.Width()
			switch child.Kind() {
			case syntax.KindNamespaceDecl:
				n := syntax.RedNode{File: res.File, Green: child, Offset: start}
				name := syntaxNamespaceDeclName(&n)
				bracketed := false
				n.ForEachChildDesc(func(part *syntax.GreenNode, partOff int) bool {
					if part.Kind() == syntax.KindStatementList {
						walk(part, partOff, name, nil)
						bracketed = true
						return false
					}
					return true
				})
				if !bracketed {
					namespace, aliases = name, nil
				}
			case syntax.KindUseDecl:
				if aliases == nil {
					aliases = make(map[string]string)
				}
				n := syntax.RedNode{File: res.File, Green: child, Offset: start}
				syntax.AppendTypedUseAliases(&n, aliases, nil, nil)
			case syntax.KindTraitDecl, syntax.KindClassDecl, syntax.KindEnumDecl, syntax.KindAnonymousClass:
				// Do not allocate method metadata for the overwhelmingly
				// common unrelated class. Only traits and classes with
				// direct use groups contribute to the projection.
				if child.Kind() == syntax.KindTraitDecl || hasDirectTraitProjectionUse(child) {
					n := syntax.RedNode{File: res.File, Green: child, Offset: start}
					decls = append(decls, readTraitProjectionDecl(filename, &n, namespace, aliases))
				}
				// A trait body's nested declarations are contextual, not
				// independent root consumers. That projection remains separate.
				if child.Kind() != syntax.KindTraitDecl {
					walk(child, start, namespace, aliases)
				}
			default:
				if !child.IsToken() {
					walk(child, start, namespace, aliases)
				}
			}
		}
	}
	walk(res.File.Green, 0, "", nil)
	return decls
}

func hasDirectTraitProjectionUse(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child.Kind() != syntax.KindMemberList {
			continue
		}
		for _, member := range child.Children() {
			if member.Kind() == syntax.KindUseTraitClause {
				return true
			}
		}
		return false
	}
	return false
}

func readTraitProjectionDecl(filename string, n *syntax.RedNode, namespace string, aliases map[string]string) traitProjectionDecl {
	decl := traitProjectionDecl{Kind: n.Kind(), Declaration: projectionLocation(filename, n)}
	if n.Kind() == syntax.KindAnonymousClass {
		decl.Name = "class@anonymous/" + filename + ":" + strconv.Itoa(n.Pos().Line)
	} else if name, _, _ := syntaxClassLikeNameAndClauses(n); name != nil {
		decl.Name = projectionName(namespace, syntax.NameText(name))
	}
	n.ForEachChildDesc(func(g *syntax.GreenNode, offset int) bool {
		if g.Kind() != syntax.KindMemberList {
			return true
		}
		members := syntax.RedNode{File: n.File, Green: g, Offset: offset}
		members.ForEachChildDesc(func(member *syntax.GreenNode, memberOff int) bool {
			m := syntax.RedNode{File: n.File, Green: member, Offset: memberOff}
			switch member.Kind() {
			case syntax.KindFunctionDecl, syntax.KindMethodDecl:
				method := traitProjectionMethod{Owner: decl.Name, Declaration: projectionLocation(filename, &m)}
				m.ForEachChildDesc(func(part *syntax.GreenNode, partOff int) bool {
					if method.Name == "" && syntax.IsNameKind(part.Kind()) {
						p := syntax.RedNode{File: n.File, Green: part, Offset: partOff}
						method.Name = indexKey(syntax.NameText(&p))
					}
					if part.Kind() == syntax.KindStatementList {
						method.HasBody = true
					}
					return true
				})
				if method.Name != "" {
					decl.Methods = append(decl.Methods, method)
				}
			case syntax.KindUseTraitClause:
				use := syntax.LowerTraitUseClauseNode(&m, n.File)
				if use == nil {
					return true
				}
				group := traitProjectionUse{Declaration: projectionLocation(filename, &m)}
				for _, name := range use.Traits {
					group.Traits = append(group.Traits, indexKey(resolveClassLikeInContext(namespace, aliases, name)))
				}
				for _, a := range use.Adaptations {
					adapt := traitProjectionAdaptation{Method: indexKey(a.Method), Alias: indexKey(a.As)}
					if a.Trait != "" {
						adapt.Trait = indexKey(resolveClassLikeInContext(namespace, aliases, a.Trait))
					}
					for _, other := range a.InsteadOf {
						adapt.InsteadOf = append(adapt.InsteadOf, indexKey(resolveClassLikeInContext(namespace, aliases, other)))
					}
					group.Adaptations = append(group.Adaptations, adapt)
				}
				decl.Uses = append(decl.Uses, group)
			}
			return true
		})
		return false
	})
	return decl
}

type projectedTraitSlot struct {
	Source  traitProjectionMethod
	Slot    string
	Through string
	Route   string
}

// projectTraitMethodContexts resolves active method source contexts for
// explicitly selected consuming files. A nil selection includes all supplied
// files. The completeness flag is false for unresolved/ambiguous/cyclic use
// groups; callers must not treat incomplete results as exhaustive.
func projectTraitMethodContexts(decls []traitProjectionDecl, selected map[string]bool) ([]traitMethodContext, bool) {
	if len(decls) == 0 {
		return nil, true
	}
	traits := make(map[string]*traitProjectionDecl)
	for i := range decls {
		decl := &decls[i]
		if decl.Kind != syntax.KindTraitDecl || decl.Name == "" {
			continue
		}
		key := indexKey(decl.Name)
		if _, exists := traits[key]; exists {
			traits[key] = nil // ambiguous duplicate declarations
		} else {
			traits[key] = decl
		}
	}
	var out []traitMethodContext
	complete := true
	for i := range decls {
		decl := &decls[i]
		if decl.Kind == syntax.KindTraitDecl || len(decl.Uses) == 0 || (selected != nil && !selected[decl.Declaration.File]) {
			continue
		}
		slots, ok := expandTraitProjection(decl, traits, make(map[string]bool))
		complete = complete && ok
		// A source method can occupy original and aliased slots; one route
		// is analysed once. Distinct diamond routes remain distinct.
		seen := make(map[struct {
			File   string
			Offset int
			Route  string
		}]bool)
		for _, slot := range slots {
			if slot.Route == "" {
				continue // own class method, not trait expansion
			}
			k := struct {
				File   string
				Offset int
				Route  string
			}{slot.Source.Declaration.File, slot.Source.Declaration.Start.Offset, slot.Route}
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, traitMethodContext{Source: slot.Source, Consumer: decl.Name, ConsumerSite: decl.Declaration, Route: slot.Route})
		}
	}
	return out, complete
}

func expandTraitProjection(decl *traitProjectionDecl, traits map[string]*traitProjectionDecl, path map[string]bool) ([]projectedTraitSlot, bool) {
	if decl.Kind == syntax.KindTraitDecl {
		key := indexKey(decl.Name)
		if path[key] {
			return nil, false
		}
		path[key] = true
		defer delete(path, key)
	}
	var slots []projectedTraitSlot
	complete := true
	for _, group := range decl.Uses {
		imported, ok := projectTraitUseGroup(group, traits, path)
		complete = complete && ok
		if ok {
			slots = append(slots, imported...)
		}
	}
	own := make(map[string]bool, len(decl.Methods))
	for _, method := range decl.Methods {
		own[method.Name] = true
	}
	// Own methods replace imported names, not aliases under distinct names.
	active := slots[:0]
	for _, slot := range slots {
		if !own[slot.Slot] {
			active = append(active, slot)
		}
	}
	// Conflicting methods of different origins without an explicit winner
	// have no proven method-body projection. Same-origin diamond paths
	// deliberately survive.
	origins := make(map[string]SourceLocation)
	conflict := make(map[string]bool)
	for _, slot := range active {
		loc, exists := origins[slot.Slot]
		if exists && loc != slot.Source.Declaration {
			conflict[slot.Slot] = true
			complete = false
		} else if !exists {
			origins[slot.Slot] = slot.Source.Declaration
		}
	}
	slots = slots[:0]
	for _, slot := range active {
		if !conflict[slot.Slot] {
			slots = append(slots, slot)
		}
	}
	for _, method := range decl.Methods {
		slots = append(slots, projectedTraitSlot{Source: method, Slot: method.Name})
	}
	return slots, complete
}

func projectTraitUseGroup(group traitProjectionUse, traits map[string]*traitProjectionDecl, path map[string]bool) ([]projectedTraitSlot, bool) {
	var candidates []projectedTraitSlot
	for ordinal, name := range group.Traits {
		trait := traits[name]
		if trait == nil {
			return nil, false
		}
		slots, ok := expandTraitProjection(trait, traits, path)
		if !ok {
			return nil, false
		}
		route := fmt.Sprintf("%s:%d/%d>", group.Declaration.File, group.Declaration.Start.Offset, ordinal)
		for _, slot := range slots {
			slot.Through = name
			slot.Route = route + slot.Route
			candidates = append(candidates, slot)
		}
	}
	// Precedence filters originals. Qualified aliases can subsequently
	// restore a losing implementation from the unfiltered candidates.
	excluded := make(map[struct{ trait, method string }]bool)
	for _, adapt := range group.Adaptations {
		if len(adapt.InsteadOf) == 0 {
			continue
		}
		winner := false
		for _, c := range candidates {
			if c.Slot == adapt.Method && c.Through == adapt.Trait {
				winner = true
				break
			}
		}
		if !winner {
			return nil, false
		}
		for _, loser := range adapt.InsteadOf {
			excluded[struct{ trait, method string }{loser, adapt.Method}] = true
		}
	}
	var active []projectedTraitSlot
	for _, c := range candidates {
		if !excluded[struct{ trait, method string }{c.Through, c.Slot}] {
			active = append(active, c)
		}
	}
	originals := active
	for _, adapt := range group.Adaptations {
		if adapt.Alias == "" {
			continue // visibility-only adaptation leaves the method slot unchanged
		}
		pool := originals
		if adapt.Trait != "" {
			pool = candidates
		}
		var matches []projectedTraitSlot
		for _, c := range pool {
			if c.Slot == adapt.Method && (adapt.Trait == "" || adapt.Trait == c.Through) {
				matches = append(matches, c)
			}
		}
		if len(matches) == 0 {
			return nil, false
		}
		// Multiple paths from the same method origin are intentional.
		for _, match := range matches {
			if match.Source.Declaration != matches[0].Source.Declaration {
				return nil, false
			}
			match.Slot = adapt.Alias
			active = append(active, match)
		}
	}
	return active, true
}
