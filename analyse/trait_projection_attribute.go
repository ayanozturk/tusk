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
	var first []traitAttributeMethodSite
	var byMethod map[traitAttributeMethodKey][]traitAttributeMethodSite
	for _, source := range sources {
		for start := 0; start < len(source.sites); {
			k := source.sites[start].key()
			end := start + 1
			for end < len(source.sites) && source.sites[end].key() == k {
				end++
			}
			group := source.sites[start:end:end]
			start = end
			if selected != nil && !selected[k.file] {
				continue
			}
			if first == nil {
				first = group
				continue
			}
			if byMethod == nil {
				byMethod = map[traitAttributeMethodKey][]traitAttributeMethodSite{first[0].key(): first}
			}
			if _, duplicate := byMethod[k]; duplicate {
				// Two contributions for the same origin are ambiguous.
				// Only separate consumer routes may duplicate a finding.
				return nil, false
			}
			byMethod[k] = group
		}
	}
	if first == nil {
		return nil, true // No candidate site: don't materialize the graph.
	}

	var declarations []traitProjectionDecl
	switch len(sources) {
	case 1:
		declarations = sources[0].declarations
	default:
		count := 0
		for _, source := range sources {
			count += len(source.declarations)
		}
		declarations = make([]traitProjectionDecl, 0, count)
		for _, source := range sources {
			declarations = append(declarations, source.declarations...)
		}
	}
	contexts, complete := projectTraitMethodContexts(declarations, selected)
	// Reserving only matched findings keeps the output slice compact even
	// when the graph contains many clean routes. For tiny outputs, the
	// second scan is unnecessary.
	var out []projectedTraitAttributeIssue
	if byMethod == nil {
		key := first[0].key()
		if len(contexts) >= 128 {
			matched := 0
			for _, context := range contexts {
				if traitAttributeContextKey(context) == key {
					matched += len(first)
				}
			}
			if matched != 0 {
				out = make([]projectedTraitAttributeIssue, 0, matched)
			}
		}
		for _, context := range contexts {
			if traitAttributeContextKey(context) == key {
				for _, site := range first {
					out = append(out, attributeIssueInContext(site.issue, context))
				}
			}
		}
		return out, complete
	}
	if len(contexts) >= 128 {
		matched := 0
		for _, context := range contexts {
			matched += len(byMethod[traitAttributeContextKey(context)])
		}
		if matched != 0 {
			out = make([]projectedTraitAttributeIssue, 0, matched)
		}
	}
	for _, context := range contexts {
		for _, site := range byMethod[traitAttributeContextKey(context)] {
			out = append(out, attributeIssueInContext(site.issue, context))
		}
	}
	return out, complete
}
