package analyse

import (
	"sort"
	"sync"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/diag"
	"github.com/ayanozturk/tusk/syntax"
)

type AnalysisIssue struct {
	Filename string
	Line     int
	Column   int
	// EndLine and EndColumn optionally carry the end of the offending
	// node's source span (see ast.Node.GetEndPos), forming a
	// [Line:Column, EndLine:EndColumn) range for editor squiggly-underline
	// diagnostics. Rules constructed via the plain issue() helper (as
	// opposed to issueSpan()) leave these zero, meaning "unknown span,
	// point diagnostic only" rather than a real zero-width range.
	EndLine   int
	EndColumn int
	Code      string
	Message   string
	// Severity is "error" (default, when empty) or "warning". Warnings
	// surface issues (e.g. deprecated API usage) that don't indicate
	// incorrect code, just something worth flagging.
	Severity    string
	SubjectKind string
	SubjectName string
}

// AsDiagnostic adapts an analysis issue to the shared representation. The
// compatibility API remains rune-coordinate based; sourceText supplies the
// exact byte span at the output boundary.
func (i AnalysisIssue) AsDiagnostic(sourceText []byte, sourceName string) diag.Diagnostic {
	severity := diag.SeverityError
	switch i.Severity {
	case "warning":
		severity = diag.SeverityWarning
	case "info":
		severity = diag.SeverityInfo
	case "hint":
		severity = diag.SeverityHint
	}
	return diag.Diagnostic{
		Filename: i.Filename,
		Source:   sourceName,
		Code:     i.Code,
		Severity: severity,
		Message:  i.Message,
		Span: diag.ByteSpanFromRunePositions(
			sourceText, i.Line, i.Column, i.EndLine, i.EndColumn,
		),
	}
}

type AnalysisRuleFunc func(filename string, nodes []ast.Node) []AnalysisIssue
type AnalysisRuleWithContextFunc func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue

type AnalysisRuleMeta struct {
	Code           string
	Level          int
	Category       string
	DefaultEnabled bool
}

type analysisRuleEntry struct {
	legacy     AnalysisRuleFunc
	contextual AnalysisRuleWithContextFunc
	meta       AnalysisRuleMeta
}

var (
	analysisRuleRegistry     = map[string]analysisRuleEntry{}
	analysisRuleRegistryLock sync.RWMutex
	sortedEntries            []analysisRuleEntry
	ruleEntriesDirty         = true
)

func RegisterAnalysisRule(code string, fn AnalysisRuleFunc) {
	RegisterAnalysisRuleWithContext(code, func(filename string, nodes []ast.Node, _ *AnalysisContext) []AnalysisIssue {
		return fn(filename, nodes)
	})
}

func RegisterAnalysisRuleWithContext(code string, fn AnalysisRuleWithContextFunc) {
	RegisterAnalysisRuleWithMeta(AnalysisRuleMeta{Code: code, Level: -1, DefaultEnabled: true}, fn)
}

func RegisterAnalysisRuleWithLevel(code string, level int, category string, fn AnalysisRuleWithContextFunc) {
	RegisterAnalysisRuleWithMeta(AnalysisRuleMeta{Code: code, Level: level, Category: category, DefaultEnabled: true}, fn)
}

func RegisterAnalysisRuleWithMeta(meta AnalysisRuleMeta, fn AnalysisRuleWithContextFunc) {
	analysisRuleRegistryLock.Lock()
	defer analysisRuleRegistryLock.Unlock()

	if meta.Code == "" {
		return
	}
	analysisRuleRegistry[meta.Code] = analysisRuleEntry{contextual: fn, meta: meta}
	ruleEntriesDirty = true
}

// Take one immutable snapshot per generation. A callback can register a
// rule without holding up readers or deadlocking on a registry write.
func ruleEntries() []analysisRuleEntry {
	analysisRuleRegistryLock.RLock()
	if !ruleEntriesDirty {
		entries := sortedEntries
		analysisRuleRegistryLock.RUnlock()
		return entries
	}
	analysisRuleRegistryLock.RUnlock()
	analysisRuleRegistryLock.Lock()
	defer analysisRuleRegistryLock.Unlock()
	if ruleEntriesDirty {
		entries := make([]analysisRuleEntry, 0, len(analysisRuleRegistry))
		for _, entry := range analysisRuleRegistry {
			entries = append(entries, entry)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].meta.Code < entries[j].meta.Code })
		sortedEntries = entries
		ruleEntriesDirty = false
	}
	return sortedEntries
}

// ListRegisteredAnalysisRuleCodes returns registered analysis rule codes in sorted order.
func ListRegisteredAnalysisRuleCodes() []string {
	var codes []string
	entries := ruleEntries()
	if len(entries) > 0 {
		codes = make([]string, len(entries))
	}
	for i := range entries {
		codes[i] = entries[i].meta.Code
	}
	return codes
}

// ListRegisteredAnalysisRuleMetadata returns a sorted snapshot of rule metadata.
func ListRegisteredAnalysisRuleMetadata() []AnalysisRuleMeta {
	entries := ruleEntries()
	metadata := make([]AnalysisRuleMeta, len(entries))
	for i := range entries {
		metadata[i] = entries[i].meta
	}
	return metadata
}

// ClearAnalysisRules removes all registered analysis rules. Useful for test isolation.
func ClearAnalysisRules() {
	analysisRuleRegistryLock.Lock()
	defer analysisRuleRegistryLock.Unlock()

	for k := range analysisRuleRegistry {
		delete(analysisRuleRegistry, k)
	}
	sortedEntries = nil
	ruleEntriesDirty = true
}

// RunAnalysisRules runs all registered analysis rules with an empty
// AnalysisContext (ctx.Content == ""). CST-direct production diagnostics
// require source content and a shared ParseResult, so callers that need those
// diagnostics must use RunAnalysisRulesWithContext with Content populated.
// The two-argument wrapper remains for AST-only compatibility callers.
func RunAnalysisRules(filename string, nodes []ast.Node) []AnalysisIssue {
	return RunAnalysisRulesWithContext(filename, nodes, nil)
}

func RunAnalysisRulesWithContext(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	if ctx == nil {
		ctx = &AnalysisContext{}
	}
	defer releaseEphemeralAnalysisState(ctx)
	// Snapshot construction may release host ingest AST for RSS. When Content
	// is present but nodes were cleared, rebuild one shared CST+AST so support
	// facts and compatibility paths can use it without a second parse.
	if len(nodes) == 0 && len(ctx.Content) > 0 && ctx.Parsed == nil {
		var res *syntax.ParseResult
		nodes, res = syntax.ParseCompactForAnalysis(ctx.Content)
		ctx.Parsed = res
		ctx.syntaxLower = nil
		ctx.preLowered = nil
		ctx.hasSyntaxRootFt = false
	}
	if len(ctx.Content) > 0 {
		_ = sharedParseResult(ctx, ctx.Content)
	}
	ensurePreLoweredIndex(ctx, nodes)
	// Populate file type context once; reuse across all rules for this file
	_ = analysisFileTypeContext(ctx, nodes)

	issues := []AnalysisIssue{}
	for _, entry := range ruleEntries() {
		code := entry.meta.Code
		// Skip disabled rules by level or DisabledIssueCodes
		if ctx.AnalysisLevel != nil {
			if entry.meta.Level < 0 || entry.meta.Level > *ctx.AnalysisLevel || !entry.meta.DefaultEnabled {
				continue
			}
		}
		if ctx.DisabledIssueCodes != nil && ctx.DisabledIssueCodes[code] {
			continue
		}

		if entry.contextual != nil {
			issues = appendEnabledIssues(issues, entry.contextual(filename, nodes, ctx), ctx.DisabledIssueCodes)
			continue
		}
		if entry.legacy != nil {
			issues = appendEnabledIssues(issues, entry.legacy(filename, nodes), ctx.DisabledIssueCodes)
		}
	}
	return issues
}

func appendEnabledIssues(dst, candidates []AnalysisIssue, disabled map[string]bool) []AnalysisIssue {
	if len(disabled) == 0 {
		return append(dst, candidates...)
	}
	for _, issue := range candidates {
		if !disabled[issue.Code] {
			dst = append(dst, issue)
		}
	}
	return dst
}
