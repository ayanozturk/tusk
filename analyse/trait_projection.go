package analyse

import (
	"bytes"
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
	return collectTraitProjectionSource(filename, res, nil)
}

func collectTraitProjectionSource(filename string, res *syntax.ParseResult, sites *[]traitAttributeMethodSite) []traitProjectionDecl {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 {
		return nil
	}
	hasTrait := projectionHasSpelling(res.File.Source, "trait")
	if !hasTrait && !projectionHasSpelling(res.File.Source, "use") {
		return nil
	}
	if sites != nil && (!hasTrait || bytes.Index(res.File.Source, []byte("#[")) == -1) {
		sites = nil
	}
	collector := traitProjectionCollector{filename: filename, file: res.File, sites: sites}
	collector.walk(res.File.Green, 0, "", nil)
	return collector.declarations
}

// Collector state is shared through nested namespace and class walks, while
// the current import scope is passed by value and changes only in its list.
type traitProjectionCollector struct {
	filename     string
	file         *syntax.File
	sites        *[]traitAttributeMethodSite
	declarations []traitProjectionDecl
}

func (c *traitProjectionCollector) walk(g *syntax.GreenNode, offset int, namespace string, aliases map[string]string) {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		start := offset
		offset += child.Width()
		switch child.Kind() {
		case syntax.KindNamespaceDecl:
			namespace, aliases = c.walkNamespace(child, start, namespace, aliases)
		case syntax.KindUseDecl:
			aliases = c.readImport(child, start, aliases)
		case syntax.KindTraitDecl, syntax.KindClassDecl, syntax.KindEnumDecl, syntax.KindAnonymousClass:
			c.walkClassLike(child, start, namespace, aliases)
		default:
			if !child.IsToken() {
				c.walk(child, start, namespace, aliases)
			}
		}
	}
}

func (c *traitProjectionCollector) walkNamespace(g *syntax.GreenNode, offset int, namespace string, aliases map[string]string) (string, map[string]string) {
	n := syntax.RedNode{File: c.file, Green: g, Offset: offset}
	name := syntaxNamespaceDeclName(&n)
	bracketed := false
	n.ForEachChildDesc(func(part *syntax.GreenNode, partOffset int) bool {
		if part.Kind() != syntax.KindStatementList {
			return true
		}
		c.walk(part, partOffset, name, nil)
		bracketed = true
		return false
	})
	if bracketed {
		return namespace, aliases
	}
	return name, nil
}

func (c *traitProjectionCollector) readImport(g *syntax.GreenNode, offset int, aliases map[string]string) map[string]string {
	if aliases == nil {
		aliases = make(map[string]string)
	}
	n := syntax.RedNode{File: c.file, Green: g, Offset: offset}
	syntax.AppendTypedUseAliases(&n, aliases, nil, nil)
	return aliases
}

func (c *traitProjectionCollector) walkClassLike(g *syntax.GreenNode, offset int, namespace string, aliases map[string]string) {
	isTrait := g.Kind() == syntax.KindTraitDecl
	// Unrelated classes contribute no method or use metadata.
	if isTrait || hasDirectTraitProjectionUse(g) {
		n := syntax.RedNode{File: c.file, Green: g, Offset: offset}
		c.declarations = append(c.declarations, readTraitProjectionDecl(c.filename, &n, namespace, aliases, c.sites))
	}
	// Nested declarations in trait bodies belong to consuming contexts,
	// rather than becoming independently collected root consumers.
	if !isTrait {
		c.walk(g, offset, namespace, aliases)
	}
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

func readTraitProjectionDecl(filename string, n *syntax.RedNode, namespace string, aliases map[string]string, sites *[]traitAttributeMethodSite) traitProjectionDecl {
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
		readTraitProjectionMembers(filename, &members, namespace, aliases, sites, &decl)
		return false
	})
	return decl
}

func readTraitProjectionMembers(filename string, members *syntax.RedNode, namespace string, aliases map[string]string, sites *[]traitAttributeMethodSite, decl *traitProjectionDecl) {
	reader := traitProjectionMethodReader{filename: filename, file: members.File, namespace: namespace, aliases: aliases, sites: sites}
	members.ForEachChildDesc(func(g *syntax.GreenNode, offset int) bool {
		n := syntax.RedNode{File: members.File, Green: g, Offset: offset}
		switch g.Kind() {
		case syntax.KindFunctionDecl, syntax.KindMethodDecl:
			method, body := readTraitProjectionMethod(filename, &n, decl.Name)
			reader.append(decl, method, body)
		case syntax.KindUseTraitClause:
			if group, ok := readTraitProjectionUse(filename, &n, namespace, aliases); ok {
				decl.Uses = append(decl.Uses, group)
			}
		}
		return true
	})
}

func readTraitProjectionMethod(filename string, n *syntax.RedNode, owner string) (traitProjectionMethod, syntaxChildRef) {
	var body syntaxChildRef
	method := traitProjectionMethod{Owner: owner, Declaration: projectionLocation(filename, n)}
	n.ForEachChildDesc(func(part *syntax.GreenNode, offset int) bool {
		if method.Name == "" && syntax.IsNameKind(part.Kind()) {
			p := syntax.RedNode{File: n.File, Green: part, Offset: offset}
			method.Name = indexKey(syntax.NameText(&p))
		}
		if part.Kind() == syntax.KindStatementList {
			method.HasBody = true
			body = syntaxChildRef{green: part, offset: offset}
		}
		return true
	})
	return method, body
}

type traitProjectionMethodReader struct {
	filename  string
	file      *syntax.File
	namespace string
	aliases   map[string]string
	sites     *[]traitAttributeMethodSite
}

func (r traitProjectionMethodReader) append(decl *traitProjectionDecl, method traitProjectionMethod, body syntaxChildRef) {
	if method.Name == "" {
		return
	}
	decl.Methods = append(decl.Methods, method)
	if r.sites != nil && decl.Kind == syntax.KindTraitDecl && method.HasBody {
		appendTraitAttributeMethodSites(r.sites, r.filename, r.file, method.Declaration.Start.Offset, body, r.namespace, r.aliases)
	}
}

func readTraitProjectionUse(filename string, n *syntax.RedNode, namespace string, aliases map[string]string) (traitProjectionUse, bool) {
	use := syntax.LowerTraitUseClauseNode(n, n.File)
	if use == nil {
		return traitProjectionUse{}, false
	}
	group := traitProjectionUse{Declaration: projectionLocation(filename, n)}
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
	return group, true
}

type projectedTraitSlot struct {
	Source  traitProjectionMethod
	Slot    string
	Through string
	Route   string
}

// projectTraitMethodContexts resolves active source-method contexts eligible
// for diagnostics. All supplied declarations (including scanned dependencies)
// participate in the graph, but a nonnil analysed set requires BOTH the
// physical originating source file and the consuming class file to be selected,
// matching the pinned PHPStan trait-body analysis. A nil set includes all
// supplied files. The completeness flag is false for unresolved, ambiguous
// or cyclic use groups; callers must not treat incomplete results as exhaustive.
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
	consumerCount := 0
	for i := range decls {
		decl := &decls[i]
		if decl.Kind != syntax.KindTraitDecl && len(decl.Uses) != 0 && (selected == nil || selected[decl.Declaration.File]) {
			consumerCount++
		}
	}
	if consumerCount == 0 {
		return nil, true
	}
	out := make([]traitMethodContext, 0, consumerCount)
	// A path is emptied on every return, including unresolved branches.
	// Reuse it for each root consumer instead of allocating a fresh map.
	path := make(map[string]bool)
	complete := true
	for i := range decls {
		decl := &decls[i]
		if decl.Kind == syntax.KindTraitDecl || len(decl.Uses) == 0 || (selected != nil && !selected[decl.Declaration.File]) {
			continue
		}
		slots, ok := expandTraitProjection(decl, traits, path)
		complete = complete && ok
		// A source method can occupy original and aliased slots; one route
		// is analysed once. Distinct diamond routes remain distinct.
		type methodRoute struct {
			File   string
			Offset int
			Route  string
		}
		var seen map[methodRoute]bool
		if len(slots) > 1 {
			seen = make(map[methodRoute]bool, len(slots))
		}
		for _, slot := range slots {
			if slot.Route == "" {
				continue // own class method, not trait expansion
			}
			if selected != nil && !selected[slot.Source.Declaration.File] {
				continue // scanned trait source is not an analysed diagnostic target
			}
			if seen != nil {
				k := methodRoute{slot.Source.Declaration.File, slot.Source.Declaration.Start.Offset, slot.Route}
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			out = append(out, traitMethodContext{Source: slot.Source, Consumer: decl.Name, ConsumerSite: decl.Declaration, Route: slot.Route})
		}
	}
	if len(out) == 0 {
		return nil, complete
	}
	return out, complete
}

func expandTraitProjection(decl *traitProjectionDecl, traits map[string]*traitProjectionDecl, path map[string]bool) ([]projectedTraitSlot, bool) {
	// Leaf declarations have no trait edges or conflict resolution. Return
	// one exactly sized source slot slice without scratch maps.
	if len(decl.Uses) == 0 {
		if len(decl.Methods) == 0 {
			return nil, true
		}
		slots := make([]projectedTraitSlot, len(decl.Methods))
		for i, method := range decl.Methods {
			slots[i] = projectedTraitSlot{Source: method, Slot: method.Name}
		}
		return slots, true
	}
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
			if len(slots) == 0 {
				slots = imported // exclusively owned by this expansion
			} else {
				slots = append(slots, imported...)
			}
		}
	}
	// Own methods replace imported names, not aliases under distinct names.
	if len(slots) != 0 && len(decl.Methods) != 0 {
		own := make(map[string]bool, len(decl.Methods))
		for _, method := range decl.Methods {
			own[method.Name] = true
		}
		active := slots[:0]
		for _, slot := range slots {
			if !own[slot.Slot] {
				active = append(active, slot)
			}
		}
		slots = active
	}
	// Conflicting methods of different origins without an explicit winner
	// have no proven method-body projection. Same-origin diamond paths
	// deliberately survive. A single active slot cannot conflict.
	if len(slots) > 1 {
		origins := make(map[string]SourceLocation)
		var conflict map[string]bool
		for _, slot := range slots {
			loc, exists := origins[slot.Slot]
			if exists && loc != slot.Source.Declaration {
				if conflict == nil {
					conflict = make(map[string]bool)
				}
				conflict[slot.Slot] = true
				complete = false
			} else if !exists {
				origins[slot.Slot] = slot.Source.Declaration
			}
		}
		if len(conflict) != 0 {
			active := slots[:0]
			for _, slot := range slots {
				if !conflict[slot.Slot] {
					active = append(active, slot)
				}
			}
			slots = active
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
		route := traitProjectionRoute(group.Declaration, ordinal)
		for i := range slots {
			slots[i].Through = name
			if slots[i].Route == "" {
				slots[i].Route = route
			} else {
				slots[i].Route = route + slots[i].Route
			}
		}
		if len(candidates) == 0 {
			candidates = slots // fresh, never shared across contexts
		} else {
			candidates = append(candidates, slots...)
		}
	}
	if len(group.Adaptations) == 0 {
		return candidates, true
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

// Format the identical stable route without fmt's per-component boxing and
// string allocations. Most source paths fit the stack scratch buffer.
func traitProjectionRoute(location SourceLocation, ordinal int) string {
	var scratch [96]byte
	b := append(scratch[:0], location.File...)
	b = append(b, ':')
	b = strconv.AppendInt(b, int64(location.Start.Offset), 10)
	b = append(b, '/')
	b = strconv.AppendInt(b, int64(ordinal), 10)
	b = append(b, '>')
	return string(b)
}
