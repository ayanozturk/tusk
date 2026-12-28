package analyse

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ayanozturk/tusk/syntax"
)

// languageCSTGoto holds a goto target collected without LowerStmtNode.
// Positions are snapshotted at walk time because syntax.Walk reuses RedNode.
type languageCSTGoto struct {
	label     string
	line      int
	column    int
	endLine   int
	endColumn int
}

type arrayKeyTracker[K comparable] struct {
	hasFirst bool
	first    K
	seen     map[K]struct{}
	sizeHint int
}

func (t *arrayKeyTracker[K]) add(k K) bool {
	if !t.hasFirst {
		t.hasFirst = true
		t.first = k
		return false
	}
	if t.seen == nil {
		if k == t.first {
			return true
		}
		t.seen = make(map[K]struct{}, t.sizeHint)
		t.seen[t.first] = struct{}{}
		t.seen[k] = struct{}{}
		return false
	}
	if _, exists := t.seen[k]; exists {
		return true
	}
	t.seen[k] = struct{}{}
	return false
}

// appendLanguageArrayIssuesFromCST is the CST-native analogue of
// checkLanguageOnNode's *ast.ArrayNode arm (duplicate literal keys).
// Avoids LowerExprNode of the whole array (including values).
func appendLanguageArrayIssuesFromCST(filename string, arr *syntax.RedNode, issues *[]AnalysisIssue) {
	if arr == nil || arr.Kind() != syntax.KindArrayExpr {
		return
	}
	sizeHint := arr.ChildCount() / 2
	if sizeHint < 4 {
		sizeHint = 4
	}
	strKeys := arrayKeyTracker[string]{sizeHint: sizeHint}
	intKeys := arrayKeyTracker[int64]{sizeHint: sizeHint}
	syntax.ForEachArrayElementKey(arr, func(el, key *syntax.RedNode) bool {
		if s, ok := syntax.LiteralStringValue(key); ok {
			if strKeys.add(s) {
				*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
					fmt.Sprintf("Array has %s duplicate key.", strconv.Quote(s))))
			}
			return true
		}
		if v, ok := syntax.LiteralIntValue(key); ok && intKeys.add(v) {
			*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
				fmt.Sprintf("Array has %s duplicate key.", strconv.FormatInt(v, 10))))
		}
		return true
	})
}

// appendLanguageUnaryIssuesFromCST handles KindUnaryExpr ++/-- writable checks.
func appendLanguageUnaryIssuesFromCST(filename string, n *syntax.RedNode, issues *[]AnalysisIssue) {
	if n == nil || n.Kind() != syntax.KindUnaryExpr {
		return
	}
	op := syntax.UnaryOperator(n)
	switch op {
	case "++", "--":
		operand := syntax.UnaryOperand(n)
		if operand == nil || syntax.IsWritableExprKind(operand) {
			return
		}
		*issues = append(*issues, issueSpanRed(filename, n, level0LanguageCode,
			fmt.Sprintf("Cannot use %s on non-variable expression.", op)))
	}
}

// appendLanguageIncludeIssuesFromCST handles KindIncludeExpr path existence
// (include/require/include_once/require_once) without LowerExprNode.
func appendLanguageIncludeIssuesFromCST(filename string, n *syntax.RedNode, pathMappings map[string]string, issues *[]AnalysisIssue) {
	if n == nil || n.Kind() != syntax.KindIncludeExpr {
		return
	}
	op := syntax.KeywordUnaryOperator(n)
	switch asciiLowerIdent(op) {
	case "include", "include_once", "require", "require_once":
	default:
		return
	}
	operand := syntax.UnaryOperand(n)
	if operand == nil {
		return
	}
	path, ok := syntax.LiteralStringValue(operand)
	if !ok {
		return
	}
	if _, err := os.Stat(resolveIncludePathWithMappings(filename, path, pathMappings)); err != nil {
		*issues = append(*issues, issueSpanRed(filename, n, level0LanguageCode,
			fmt.Sprintf("Path in %s() \"%s\" is not a file or it does not exist.", op, path)))
	}
}

// appendLanguageCastIssuesFromCST handles KindCastExpr void/unset bans.
func appendLanguageCastIssuesFromCST(filename string, n *syntax.RedNode, issues *[]AnalysisIssue) {
	if n == nil || n.Kind() != syntax.KindCastExpr {
		return
	}
	typ := syntax.CastTypeName(n)
	if !strings.EqualFold(typ, "unset") && !strings.EqualFold(typ, "void") {
		return
	}
	*issues = append(*issues, issueSpanRed(filename, n, level0LanguageCode,
		fmt.Sprintf("Cannot cast to %s.", typ)))
}

// appendUnsetCastsInSkippedSwitch completes the PHP 8.x unset-cast check
// without enabling unrelated legacy language checks in previously skipped
// switch subtrees. The cheap source test skips traversal when no spelling of
// the ASCII keyword can occur. It is only a prefilter, never a diagnostic.
func appendUnsetCastsInSkippedSwitch(filename string, n *syntax.RedNode, issues *[]AnalysisIssue) {
	span := n.Span()
	if n.File != nil && span.Start >= 0 && span.End <= len(n.File.Source) && span.Start <= span.End &&
		!containsUnsetKeyword(n.File.Source[span.Start:span.End]) {
		return
	}
	syntax.Walk(n, func(child *syntax.RedNode) bool {
		if child.Kind() == syntax.KindCastExpr && strings.EqualFold(syntax.CastTypeName(child), "unset") {
			appendLanguageCastIssuesFromCST(filename, child, issues)
		}
		return true
	})
}

func containsUnsetKeyword(source []byte) bool {
	if len(source) < 5 {
		return false
	}
	for _, n := range [...]byte{'n', 'N'} {
		for offset := 1; offset+3 < len(source); {
			relative := bytes.IndexByte(source[offset:len(source)-3], n)
			if relative < 0 {
				break
			}
			i := offset + relative
			if source[i-1]|32 == 'u' && source[i+1]|32 == 's' &&
				source[i+2]|32 == 'e' && source[i+3]|32 == 't' {
				return true
			}
			offset = i + 1
		}
	}
	return false
}

// collectLanguageLabelGotoFromCST records labels / gotos without LowerStmtNode.
func collectLanguageLabelGotoFromCST(n *syntax.RedNode, labels map[string]struct{}, gotos *[]languageCSTGoto) {
	if n == nil {
		return
	}
	name := syntax.LabelOrGotoName(n)
	if name == "" {
		return
	}
	switch n.Kind() {
	case syntax.KindLabelStmt:
		labels[name] = struct{}{}
	case syntax.KindGotoStmt:
		start, end := n.Pos(), n.EndPos()
		*gotos = append(*gotos, languageCSTGoto{
			label:     name,
			line:      start.Line,
			column:    start.Column,
			endLine:   end.Line,
			endColumn: end.Column,
		})
	}
}

func appendUndefinedGotoIssuesFromCST(filename string, labels map[string]struct{}, gotos []languageCSTGoto, issues *[]AnalysisIssue) {
	for _, g := range gotos {
		if _, ok := labels[g.label]; ok {
			continue
		}
		*issues = append(*issues, AnalysisIssue{
			Filename:  filename,
			Line:      g.line,
			Column:    g.column,
			EndLine:   g.endLine,
			EndColumn: g.endColumn,
			Code:      level0LanguageCode,
			Message:   fmt.Sprintf("Goto to undefined label %s.", g.label),
		})
	}
}

func literalKeyFromCST(n *syntax.RedNode) (string, bool) {
	if n == nil {
		return "", false
	}
	if s, ok := syntax.LiteralStringValue(n); ok {
		return strconv.Quote(s), true
	}
	if v, ok := syntax.LiteralIntValue(n); ok {
		return strconv.FormatInt(v, 10), true
	}
	return "", false
}

// appendLanguageNonCallIssuesFromCST dispatches remaining flat-language kinds
// that previously paid LowerExprNode / LowerStmtNode.
func appendLanguageNonCallIssuesFromCST(filename string, n *syntax.RedNode, pathMappings map[string]string, labels map[string]struct{}, gotos *[]languageCSTGoto, issues *[]AnalysisIssue) {
	if n == nil {
		return
	}
	switch n.Kind() {
	case syntax.KindLabelStmt, syntax.KindGotoStmt:
		collectLanguageLabelGotoFromCST(n, labels, gotos)
	case syntax.KindArrayExpr:
		appendLanguageArrayIssuesFromCST(filename, n, issues)
	case syntax.KindUnaryExpr:
		appendLanguageUnaryIssuesFromCST(filename, n, issues)
	case syntax.KindIncludeExpr:
		appendLanguageIncludeIssuesFromCST(filename, n, pathMappings, issues)
	case syntax.KindCastExpr:
		appendLanguageCastIssuesFromCST(filename, n, issues)
	}
}
