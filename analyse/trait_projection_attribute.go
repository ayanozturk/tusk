package analyse

import (
	"bytes"
	"maps"

	"github.com/ayanozturk/tusk/syntax"
)

// Each contribution is owned by its physical source file and retains no
// AST, parse result, or source bytes. It can be collected as each file is
// parsed, even for scanned dependencies. It is not a production index yet.
type traitAttributeProjectionSource struct {
	declarations []traitProjectionDecl
	sites        []traitAttributeMethodSite
}

type traitAttributeMethodSite struct {
	methodOffset int
	issue        AnalysisIssue
}

type projectedTraitAttributeIssue struct {
	Issue        AnalysisIssue
	Consumer     string
	ConsumerSite SourceLocation
	Route        string
}

func collectTraitAttributeProjectionSource(filename string, res *syntax.ParseResult) traitAttributeProjectionSource {
	var source traitAttributeProjectionSource
	source.declarations = collectTraitProjectionSource(filename, res, &source.sites)
	return source
}

func appendTraitAttributeMethodSites(sites *[]traitAttributeMethodSite, filename string, file *syntax.File, methodOffset int, body syntaxChildRef, namespace string, aliases map[string]string) {
	end := body.offset + body.green.Width()
	last := bytes.LastIndex(file.Source[body.offset:end], []byte("#["))
	if last < 0 {
		return
	}
	var issues []AnalysisIssue
	check := traitAttributeCheck{filename: filename, file: file, issues: &issues, lastAttribute: body.offset + last}
	// The body walk can encounter a recovered import. Its local alias
	// changes must not affect later declarations in the enclosing scope.
	check.walk(body.green, body.offset, namespace, maps.Clone(aliases))
	for _, issue := range issues {
		*sites = append(*sites, traitAttributeMethodSite{methodOffset: methodOffset, issue: issue})
	}
}

type traitAttributeMethodKey struct {
	file   string
	offset int
}

func (s traitAttributeMethodSite) key() traitAttributeMethodKey {
	return traitAttributeMethodKey{s.issue.Filename, s.methodOffset}
}

func traitAttributeContextKey(context traitMethodContext) traitAttributeMethodKey {
	return traitAttributeMethodKey{context.Source.Declaration.File, context.Source.Declaration.Start.Offset}
}

func attributeIssueInContext(issue AnalysisIssue, context traitMethodContext) projectedTraitAttributeIssue {
	return projectedTraitAttributeIssue{Issue: issue, Consumer: context.Consumer, ConsumerSite: context.ConsumerSite, Route: context.Route}
}

// Sources are supplied in deterministic source order. A site is emitted once
// per active origin-method route. Ordinary trait declarations aren't sites;
// the independent declaration check keeps responsibility for those.
func projectTraitAttributeSites(sources []traitAttributeProjectionSource, selected map[string]bool) ([]projectedTraitAttributeIssue, bool) {
	// A single source without candidates is the common clean-file path.
	// It does not need the grouping helper or graph materialization.
	if len(sources) == 1 && len(sources[0].sites) == 0 {
		return nil, true
	}
	sites, valid := indexTraitAttributeSites(sources, selected)
	if !valid {
		return nil, false
	}
	if sites.first == nil {
		return nil, true
	}
	contexts, complete := projectTraitMethodContexts(traitProjectionDeclarations(sources), selected)
	if sites.byMethod == nil {
		return projectSingleAttributeSiteGroup(contexts, sites.first), complete
	}
	return projectIndexedAttributeSiteGroups(contexts, sites.byMethod), complete
}

// Keep a lone source group as a slice; allocate the lookup table only when
// a second distinct source group needs indexing.
type traitAttributeSiteIndex struct {
	first    []traitAttributeMethodSite
	byMethod map[traitAttributeMethodKey][]traitAttributeMethodSite
}

func (idx *traitAttributeSiteIndex) add(key traitAttributeMethodKey, group []traitAttributeMethodSite) bool {
	if idx.first == nil {
		idx.first = group
		return true
	}
	if idx.byMethod == nil {
		idx.byMethod = map[traitAttributeMethodKey][]traitAttributeMethodSite{idx.first[0].key(): idx.first}
	}
	if _, duplicate := idx.byMethod[key]; duplicate {
		return false
	}
	idx.byMethod[key] = group
	return true
}

func indexTraitAttributeSites(sources []traitAttributeProjectionSource, selected map[string]bool) (traitAttributeSiteIndex, bool) {
	var idx traitAttributeSiteIndex
	for _, source := range sources {
		for start := 0; start < len(source.sites); {
			key, end := nextTraitAttributeSiteGroup(source.sites, start)
			group := source.sites[start:end:end]
			start = end
			if selected != nil && !selected[key.file] {
				continue
			}
			// Duplicate producer records cannot invent consumer routes.
			if !idx.add(key, group) {
				return traitAttributeSiteIndex{}, false
			}
		}
	}
	return idx, true
}

func nextTraitAttributeSiteGroup(sites []traitAttributeMethodSite, start int) (traitAttributeMethodKey, int) {
	key := sites[start].key()
	end := start + 1
	for end < len(sites) && sites[end].key() == key {
		end++
	}
	return key, end
}

func traitProjectionDeclarations(sources []traitAttributeProjectionSource) []traitProjectionDecl {
	if len(sources) == 1 {
		return sources[0].declarations
	}
	count := 0
	for _, source := range sources {
		count += len(source.declarations)
	}
	declarations := make([]traitProjectionDecl, 0, count)
	for _, source := range sources {
		declarations = append(declarations, source.declarations...)
	}
	return declarations
}

const attributeSiteReservationThreshold = 128

func reserveAttributeProjection(matched int) []projectedTraitAttributeIssue {
	if matched == 0 {
		return nil
	}
	return make([]projectedTraitAttributeIssue, 0, matched)
}

func singleAttributeSiteReservation(contexts []traitMethodContext, key traitAttributeMethodKey, groupSize int) []projectedTraitAttributeIssue {
	if len(contexts) < attributeSiteReservationThreshold {
		return nil
	}
	matched := 0
	for _, context := range contexts {
		if traitAttributeContextKey(context) == key {
			matched += groupSize
		}
	}
	return reserveAttributeProjection(matched)
}

func projectSingleAttributeSiteGroup(contexts []traitMethodContext, group []traitAttributeMethodSite) []projectedTraitAttributeIssue {
	key := group[0].key()
	out := singleAttributeSiteReservation(contexts, key, len(group))
	for _, context := range contexts {
		if traitAttributeContextKey(context) != key {
			continue
		}
		out = appendAttributeIssuesInContext(out, group, context)
	}
	return out
}

func indexedAttributeSiteReservation(contexts []traitMethodContext, byMethod map[traitAttributeMethodKey][]traitAttributeMethodSite) []projectedTraitAttributeIssue {
	if len(contexts) < attributeSiteReservationThreshold {
		return nil
	}
	matched := 0
	for _, context := range contexts {
		matched += len(byMethod[traitAttributeContextKey(context)])
	}
	return reserveAttributeProjection(matched)
}

func projectIndexedAttributeSiteGroups(contexts []traitMethodContext, byMethod map[traitAttributeMethodKey][]traitAttributeMethodSite) []projectedTraitAttributeIssue {
	out := indexedAttributeSiteReservation(contexts, byMethod)
	for _, context := range contexts {
		out = appendAttributeIssuesInContext(out, byMethod[traitAttributeContextKey(context)], context)
	}
	return out
}

func appendAttributeIssuesInContext(out []projectedTraitAttributeIssue, sites []traitAttributeMethodSite, context traitMethodContext) []projectedTraitAttributeIssue {
	for _, site := range sites {
		out = append(out, attributeIssueInContext(site.issue, context))
	}
	return out
}
