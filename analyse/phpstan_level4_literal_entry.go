package analyse

import (
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

const (
	level4ExhaustiveStringOrCode    = "Level4.ExhaustiveStringOr"
	level4CertainStringIdentityCode = "Level4.CertainStringIdentity"
)

func init() {
	for _, code := range []string{level4ExhaustiveStringOrCode, level4CertainStringIdentityCode} {
		RegisterAnalysisRuleWithLevel(code, 4, "level4", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
			return filterIssuesByCode(ensureArgCallDiagnostics(filename, nodes, ctx).literalEntryIssues, code)
		})
	}
}

// Entry checks use a documented two-value parameter before any arbitrary
// statement, call or alias can invalidate its type. Do not use later scope
// refinements as proof of tautology until their invalidation is modelled.
func mayCheckLiteralEntry(ctx *AnalysisContext, fn *ast.FunctionNode) bool {
	// The legacy receiver fallback can walk the same functions again.
	// Collect entry diagnostics only during the shared argument pass.
	if ctx.hasArgCallDiagnostics || fn.PHPDoc == nil || !analysisLevelAtLeast(ctx, 4) ||
		ctx.DisabledIssueCodes[level4ExhaustiveStringOrCode] && ctx.DisabledIssueCodes[level4CertainStringIdentityCode] {
		return false
	}
	for _, param := range fn.PHPDoc.Params {
		if _, _, ok := literalEntryChoices(param.Type); ok {
			return true
		}
	}
	return false
}

// Only explicit unions of two unescaped quoted literals are in scope. In
// particular an escaped pipe must not be mistaken for a union separator.
func literalEntryChoices(raw string) (string, string, bool) {
	l, r, ok := strings.Cut(raw, "|")
	if !ok {
		return "", "", false
	}
	left, leftOK := simpleEntryLiteral(l)
	right, rightOK := simpleEntryLiteral(r)
	return left, right, leftOK && rightOK && left != right
}

func simpleEntryLiteral(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || (raw[0] != '\'' && raw[0] != '"') || raw[len(raw)-1] != raw[0] {
		return "", false
	}
	value := raw[1 : len(raw)-1]
	return value, !strings.ContainsAny(value, "\\|'\"\r\n")
}

func strictEntryStringCompare(node ast.Node) (string, string, bool) {
	comparison, ok := node.(*ast.BinaryExpr)
	if !ok || comparison.Operator != "===" {
		return "", "", false
	}
	return stringLiteralComparedVariable(comparison.Left, comparison.Right)
}

func exhaustiveEntryParameter(fn *ast.FunctionNode, scope *functionScope, name, left, right string) bool {
	if left == right {
		return false
	}
	for _, node := range fn.Params {
		param, ok := node.(*ast.ParamNode)
		if !ok || param.Name != name {
			continue
		}
		if param.IsByRef || param.IsVariadic || param.DefaultValue != nil ||
			param.TypeHint != nil && !strings.EqualFold(ast.TypeText(param.TypeHint), "string") {
			return false
		}
		a, b, ok := literalEntryChoices(fn.PHPDoc.GetParamTypeFromPHPDoc(name))
		if !ok || !((a == left && b == right) || (a == right && b == left)) {
			return false
		}
		typ, found := scope.variable(name)
		if !found || len(typ.atoms) != 2 || len(typ.alternatives) != 2 {
			return false
		}
		_, hasLeft := typ.atoms["string-literal:"+left]
		_, hasRight := typ.atoms["string-literal:"+right]
		return hasLeft && hasRight
	}
	return false
}

// Check both AST and CST-produced entry statements with the same proof.
func appendLiteralEntryIssues(ctx *AnalysisContext, filename string, fn *ast.FunctionNode, scope *functionScope, first, next ast.Node) {
	var left, right ast.Node
	var disjunction *ast.BinaryExpr
	switch entry := first.(type) {
	case *ast.ReturnNode:
		expression, ok := entry.Expr.(*ast.BinaryExpr)
		if !ok || expression.Operator != "||" || entry.PHPDoc != nil {
			return
		}
		disjunction, left, right = expression, expression.Left, expression.Right
	case *ast.IfNode:
		result, ok := next.(*ast.ReturnNode)
		if !ok || result.PHPDoc != nil || entry.Else != nil || len(entry.ElseIfs) != 0 || len(entry.Body) != 1 {
			return
		}
		exit, ok := entry.Body[0].(*ast.ReturnNode)
		if !ok {
			return
		}
		switch exit.Expr.(type) {
		case *ast.BooleanLiteral, *ast.BooleanNode:
		default:
			return
		}
		left, right = entry.Condition, result.Expr
	default:
		return
	}
	leftName, leftValue, leftOK := strictEntryStringCompare(left)
	rightName, rightValue, rightOK := strictEntryStringCompare(right)
	if !leftOK || !rightOK || leftName != rightName ||
		!exhaustiveEntryParameter(fn, scope, leftName, leftValue, rightValue) {
		return
	}
	if disjunction != nil {
		ctx.literalEntryIssues = append(ctx.literalEntryIssues, issueSpan(filename, disjunction,
			level4ExhaustiveStringOrCode, "Both documented values are covered; this || expression is always true."))
	}
	ctx.literalEntryIssues = append(ctx.literalEntryIssues, issueSpan(filename, right,
		level4CertainStringIdentityCode, "Only the remaining documented value reaches this strict comparison, so it is always true."))
}
