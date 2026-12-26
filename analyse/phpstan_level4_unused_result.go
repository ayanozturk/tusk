package analyse

import (
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

const level4UnusedResultCode = "Level4.UnusedMethodResult"

func init() {
	RegisterAnalysisRuleWithLevel(level4UnusedResultCode, 4, "level4", checkUnusedMethodResult)
}

func checkUnusedMethodResult(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	return filterIssuesByCode(methodReceiverIssuesForFile(filename, nodes, ctx), level4UnusedResultCode)
}

// Only a standalone expression discards the value. Resolve the receiver
// before assuming that a getter has the built-in Throwable contract.
func checkDiscardedGetter(filename string, call *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext) {
	if len(call.Args) != 0 || !strings.EqualFold(call.Method, "getMessage") || !analysisLevelAtLeast(ctx, 4) {
		return
	}
	typ := inferTypeWithFacts(filename, call.Object, scope, ctx)
	if call.Nullsafe {
		typ = typ.withoutBuiltin("null")
	}
	name, ok := typ.SingleClassName()
	if !ok || !(strings.EqualFold(name, "Throwable") || strings.EqualFold(name, "Exception") || strings.EqualFold(name, "Error")) {
		return
	}
	ctx.methodReceiverIssues = append(ctx.methodReceiverIssues, issueSpan(filename, call, level4UnusedResultCode, "The return value of "+name+"::getMessage() is unused."))
}
