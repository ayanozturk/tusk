package analyse

import (
	"bytes"
	"strings"

	"github.com/ayanozturk/tusk/syntax"
)

// Only explicit PHP 8.5 analysis enables the nonstandard-cast warning.
// Keep the default PHP 8.3 path free of additional tree traversal.
func appendDeprecatedCastIssues(filename string, res *syntax.ParseResult, version string, issues *[]AnalysisIssue) {
	version = strings.TrimSpace(version)
	if (version != "8.5" && !strings.HasPrefix(version, "8.5.")) || res == nil || res.File == nil || res.File.Root == nil {
		return
	}
	if !mightContainDeprecatedCast(res.File.Source) {
		return
	}
	walkDeprecatedCastIssues(filename, res, issues)
}

// This is only a prefilter. The CST determines whether the candidate is
// actually a cast; comments/other unexpected trivia take the conservative path.
func mightContainDeprecatedCast(source []byte) bool {
	for {
		index := bytes.IndexByte(source, '(')
		if index < 0 {
			return false
		}
		source = source[index+1:]
		if deprecatedCastPrefix(source) {
			return true
		}
	}
}

func deprecatedCastPrefix(candidate []byte) bool {
	for len(candidate) != 0 && candidate[0] <= ' ' {
		candidate = candidate[1:]
	}
	if len(candidate) == 0 {
		return false
	}
	if candidate[0] == '/' || candidate[0] == '#' || candidate[0] >= 0x80 {
		return true
	}
	switch candidate[0] | 0x20 {
	case 'i':
		return hasFoldedPrefix(candidate, "integer")
	case 'b':
		return hasFoldedPrefix(candidate, "boolean") || hasFoldedPrefix(candidate, "binary")
	case 'd':
		return hasFoldedPrefix(candidate, "double")
	default:
		return false
	}
}

func hasFoldedPrefix(candidate []byte, spelling string) bool {
	return len(candidate) >= len(spelling) && strings.EqualFold(string(candidate[:len(spelling)]), spelling)
}

func walkDeprecatedCastIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	node := syntax.RedNode{File: res.File}
	walkDeprecatedCastNode(filename, &node, res.File.Root.Green, res.File.Root.Offset, issues)
}

func walkDeprecatedCastNode(filename string, node *syntax.RedNode, g *syntax.GreenNode, offset int, issues *[]AnalysisIssue) {
	if g == nil || g.Kind() == syntax.KindTraitDecl {
		// Trait diagnostics are consumer-scoped; do not report an
		// unprojected declaration as a stock finding.
		return
	}
	node.Green, node.Offset = g, offset
	if g.Kind() == syntax.KindCastExpr {
		appendDeprecatedCastFinding(filename, node, issues)
	}
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if !child.IsToken() {
			walkDeprecatedCastNode(filename, node, child, offset, issues)
		}
		offset += child.Width()
	}
}

func appendDeprecatedCastFinding(filename string, node *syntax.RedNode, issues *[]AnalysisIssue) {
	if message := deprecatedCastMessage(syntax.CastTypeName(node)); message != "" {
		*issues = append(*issues, issueSpanRed(filename, node, level0LanguageCode, message))
	}
}

func deprecatedCastMessage(spelling string) string {
	switch strings.ToLower(spelling) {
	case "integer":
		return "Non-standard (integer) cast is deprecated in PHP 8.5. Use (int) instead."
	case "boolean":
		return "Non-standard (boolean) cast is deprecated in PHP 8.5. Use (bool) instead."
	case "double":
		return "Non-standard (double) cast is deprecated in PHP 8.5. Use (float) instead."
	case "binary":
		return "Non-standard (binary) cast is deprecated in PHP 8.5. Use (string) instead."
	default:
		return ""
	}
}
