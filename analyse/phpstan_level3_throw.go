package analyse

import (
	"fmt"

	"github.com/ayanozturk/tusk/ast"
)

const level3ThrowTypeCode = "Level3.ThrowType"

func checkLevel3ThrowTypes(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	return throwTypeIssuesForFile(filename, nodes, ctx)
}

func appendThrowTypeOnNode(filename string, node ast.Node, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	throwNode, ok := node.(*ast.ThrowNode)
	if !ok {
		return
	}

	className := resolveThrownClassName(throwNode.Expr, ft)
	if className == "" || isSpecialClassName(className) {
		return
	}
	resolved, ok := resolveClassView(ctx.Resolver, className)
	if !ok {
		return
	}
	if resolved.Kind == "trait" || resolved.Kind == "enum" {
		*issues = append(*issues, issueSpan(filename, throwNode, level3ThrowTypeCode, fmt.Sprintf("Cannot throw %s %s.", resolved.Kind, resolved.Name)))
		return
	}
	if !isThrowableClass(className, ctx.Resolver) {
		*issues = append(*issues, issueSpan(filename, throwNode, level3ThrowTypeCode, fmt.Sprintf("Invalid type %s to throw.", resolved.Name)))
	}
}

func init() {
	RegisterAnalysisRuleWithLevel(level3ThrowTypeCode, 3, "level3", checkLevel3ThrowTypes)
}
