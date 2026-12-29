package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
)

// CheckLanguageIssuesFromCST is the CST-direct analogue of Level0Rule's
// language checks (level0LanguageCode/level0InvocationCode): undefined goto
// labels, duplicate array literal keys, include/require path existence,
// ++/-- on non-writable expressions, void/unset casts, invalid regex
// patterns, and printf/sprintf placeholder counts.
//
// checkLanguageOnNode ignores its FileTypeContext parameter, so unlike
// walkAllWithFileContext-driven rules this check needs no namespace/class/
// function scope at all - it walks the CST flatly with syntax.Walk.
// The language checks share a flat traversal with the other context-free
// diagnostics. Variadic declarations are also checked inside switches.
func CheckLanguageIssuesFromCST(filename string, content []byte) []AnalysisIssue {
	return collectFusedFlatCSTDiagnostics(filename, syntax.Parse(content), nil).language
}
