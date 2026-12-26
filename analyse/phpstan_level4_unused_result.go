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

// Reuse the receiver type from the shared method walk. A matching name
// alone does not prove that a user-defined method is side-effect free.
func appendDiscardedGetter(filename string, call *ast.MethodCallNode, typ Type, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if len(call.Args) != 0 || len(call.Method) < 7 || !strings.EqualFold(call.Method[:3], "get") {
		return
	}
	switch asciiLowerIdent(call.Method) {
	case "getmessage", "getcode", "getfile", "getline", "gettrace", "gettraceasstring", "getprevious":
	default:
		return
	}
	if call.Nullsafe && typ.hasBuiltin("null") {
		typ = typ.withoutBuiltin("null")
	}
	name, ok := typ.SingleClassName()
	if !ok {
		return
	}
	if !builtinThrowable(name) {
		method, ok := resolveMethodView(ctx.Resolver, name, call.Method)
		if !ok || !builtinThrowable(method.DeclaringClass) {
			return
		}
	}
	*issues = append(*issues, issueSpan(filename, call, level4UnusedResultCode, "The return value of "+name+"::"+call.Method+"() is unused."))
}

func builtinThrowable(name string) bool {
	return strings.EqualFold(name, "Throwable") || strings.EqualFold(name, "Exception") || strings.EqualFold(name, "Error")
}
