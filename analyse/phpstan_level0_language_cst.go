package analyse

import (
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

// appendLanguageArrayIssuesFromCST is the CST-native analogue of
// checkLanguageOnNode's *ast.ArrayNode arm (duplicate literal keys).
// Avoids LowerExprNode of the whole array (including values).
func appendLanguageArrayIssuesFromCST(filename string, arr *syntax.RedNode, issues *[]AnalysisIssue) {
	if arr == nil || arr.Kind() != syntax.KindArrayExpr {
		return
	}
	var (
		hasFirstStr bool
		firstStr    string
		seenStr     map[string]struct{}

		hasFirstInt bool
		firstInt    int64
		seenInt     map[int64]struct{}
	)
	sizeHint := arr.ChildCount() / 2
	if sizeHint < 4 {
		sizeHint = 4
	}
	syntax.ForEachArrayElementKey(arr, func(el, key *syntax.RedNode) bool {
		if s, ok := syntax.LiteralStringValue(key); ok {
			if !hasFirstStr {
				hasFirstStr = true
				firstStr = s
				return true
			}
			if seenStr == nil {
				if s == firstStr {
					*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
						fmt.Sprintf("Array has %s duplicate key.", strconv.Quote(s))))
					return true
				}
				seenStr = make(map[string]struct{}, sizeHint)
				seenStr[firstStr] = struct{}{}
				seenStr[s] = struct{}{}
				return true
			}
			if _, exists := seenStr[s]; exists {
				*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
					fmt.Sprintf("Array has %s duplicate key.", strconv.Quote(s))))
				return true
			}
			seenStr[s] = struct{}{}
			return true
		}
		if v, ok := syntax.LiteralIntValue(key); ok {
			if !hasFirstInt {
				hasFirstInt = true
				firstInt = v
				return true
			}
			if seenInt == nil {
				if v == firstInt {
					*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
						fmt.Sprintf("Array has %s duplicate key.", strconv.FormatInt(v, 10))))
					return true
				}
				seenInt = make(map[int64]struct{}, sizeHint)
				seenInt[firstInt] = struct{}{}
				seenInt[v] = struct{}{}
				return true
			}
			if _, exists := seenInt[v]; exists {
				*issues = append(*issues, issueSpanRed(filename, el, level0LanguageCode,
					fmt.Sprintf("Array has %s duplicate key.", strconv.FormatInt(v, 10))))
				return true
			}
			seenInt[v] = struct{}{}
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
func appendLanguageIncludeIssuesFromCST(filename string, n *syntax.RedNode, issues *[]AnalysisIssue) {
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
	if _, err := os.Stat(resolveIncludePath(filename, path)); err != nil {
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
func appendLanguageNonCallIssuesFromCST(filename string, n *syntax.RedNode, labels map[string]struct{}, gotos *[]languageCSTGoto, issues *[]AnalysisIssue) {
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
		appendLanguageIncludeIssuesFromCST(filename, n, issues)
	case syntax.KindCastExpr:
		appendLanguageCastIssuesFromCST(filename, n, issues)
	}
}