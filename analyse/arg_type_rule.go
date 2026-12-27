package analyse

import (
	"fmt"
	"github.com/ayanozturk/tusk/ast"
	"math"
	"strconv"
	"strings"
)

type ArgumentTypeRule struct{}

type semanticExpressionObserver func(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext)

func (r *ArgumentTypeRule) CheckIssues(nodes []ast.Node, filename string, ctx *AnalysisContext) []AnalysisIssue {
	ctx = ensureArgCallDiagnostics(filename, nodes, ctx)
	return ctx.argTypeIssues
}

func ensureArgCallDiagnostics(filename string, nodes []ast.Node, ctx *AnalysisContext) *AnalysisContext {
	if ctx == nil {
		ctx = &AnalysisContext{}
	}
	if ctx.hasArgCallDiagnostics {
		return ctx
	}
	if ctx.Content != nil {
		return ensureArgCallDiagnosticsFromCST(filename, nodes, ctx)
	}
	var typeIssues []AnalysisIssue
	var typeIssueSink *[]AnalysisIssue
	if analysisLevelAtLeast(ctx, 5) {
		typeIssueSink = &typeIssues
	}
	ctx.argCountSink = &ctx.argCountIssues
	ctx.deprecatedCallSink = &ctx.deprecatedCallIssues
	ctx.deprecatedCallSeen = make(map[ast.Node]struct{})
	if !ctx.hasAssignmentTypeIssues {
		ctx.assignmentTypeSink = &ctx.assignmentTypeIssues
	}
	var observe semanticExpressionObserver
	if ctx.Resolver != nil && analysisLevelAtLeast(ctx, 2) {
		seen := make(map[*ast.MethodCallNode]struct{})
		observe = func(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) {
			call, ok := expr.(*ast.MethodCallNode)
			if !ok {
				return
			}
			if _, exists := seen[call]; exists {
				return
			}
			seen[call] = struct{}{}
			appendMethodReceiverIssuesForCall(filename, call, scope, ctx, &ctx.methodReceiverIssues)
		}
	}
	fileCtx := analysisFileTypeContext(ctx, nodes)
	walkArgCallDeclarations(nodes, nil, ctx, filename, fileCtx, typeIssueSink, observe)
	ctx.argCountSink = nil
	ctx.deprecatedCallSink = nil
	ctx.deprecatedCallSeen = nil
	ctx.assignmentTypeSink = nil
	if observe != nil {
		ctx.hasMethodReceiverIssues = true
	}
	ctx.argTypeIssues = typeIssues
	ctx.hasArgCallDiagnostics = true
	ctx.hasAssignmentTypeIssues = true
	return ctx
}

func walkArgCallDeclarations(nodes []ast.Node, class *ast.ClassNode, ctx *AnalysisContext, filename string, fileCtx FileTypeContext, typeIssueSink *[]AnalysisIssue, observe semanticExpressionObserver) {
	var fileScope *functionScope
	for _, node := range nodes {
		switch n := node.(type) {
		case *ast.NamespaceNode:
			walkArgCallDeclarations(n.Body, class, ctx, filename, fileCtx, typeIssueSink, observe)
		case *ast.ClassNode:
			for _, property := range n.Properties {
				walkArgCallProperty(property, n, ctx, filename, fileCtx, typeIssueSink, observe)
			}
			walkArgCallDeclarations(n.Methods, n, ctx, filename, fileCtx, typeIssueSink, observe)
		case *ast.InterfaceNode:
			walkArgCallDeclarations(n.Members, class, ctx, filename, fileCtx, typeIssueSink, observe)
		case *ast.TraitNode:
			traitClass := class
			if n.Name != nil {
				traitClass = &ast.ClassNode{Name: n.Name.Name}
			}
			walkArgCallDeclarations(n.Body, traitClass, ctx, filename, fileCtx, typeIssueSink, observe)
		case *ast.EnumNode:
			enumClass := &ast.ClassNode{Name: n.Name}
			walkArgCallDeclarations(n.Methods, enumClass, ctx, filename, fileCtx, typeIssueSink, observe)
		case *ast.FunctionNode:
			fnScope := analysisFunctionScope(ctx, class, n, fileCtx)
			walkStatementsForArgTypesUsing(n.Body, fnScope, ctx, filename, typeIssueSink, observe)
		case *ast.PropertyNode:
			walkArgCallProperty(n, class, ctx, filename, fileCtx, typeIssueSink, observe)
		default:
			if fileScope == nil {
				fileScope = newFunctionScopeWithContext(ctx, class, &ast.FunctionNode{}, fileCtx)
			}
			walkStatementsForArgTypesUsing([]ast.Node{node}, fileScope, ctx, filename, typeIssueSink, observe)
		}
	}
}

func walkArgCallProperty(property ast.Node, class *ast.ClassNode, ctx *AnalysisContext, filename string, fileCtx FileTypeContext, typeIssueSink *[]AnalysisIssue, observe semanticExpressionObserver) {
	prop, ok := property.(*ast.PropertyNode)
	if !ok {
		return
	}
	scope := newFunctionScopeWithContext(ctx, class, &ast.FunctionNode{}, fileCtx)
	walkExprForArgTypesUsing(prop.DefaultValue, scope, ctx, filename, typeIssueSink, observe)
	for _, hook := range prop.Hooks {
		walkExprForArgTypesUsing(hook.Expr, scope, ctx, filename, typeIssueSink, observe)
		walkStatementsForArgTypesUsing(hook.Body, scope, ctx, filename, typeIssueSink, observe)
	}
}

func walkStatementsForArgTypes(nodes []ast.Node, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue) {
	walkStatementsForArgTypesUsing(nodes, scope, ctx, filename, issues, nil)
}

func walkStatementsForArgTypesUsing(nodes []ast.Node, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue, observe semanticExpressionObserver) {
	for nodeIndex, node := range nodes {
		switch n := node.(type) {
		case *ast.ExpressionStmt:
			applyExpressionStmtVarDocBefore(scope, n)
			// Echo statements also lower to ExpressionStmt, with the keyword
			// preceding the call. Only bare calls discard their result.
			if call, ok := n.Expr.(*ast.MethodCallNode); ok && n.Pos.Offset == call.Pos.Offset && observe != nil && ctx != nil {
				previous := ctx.discardedCall
				ctx.discardedCall = call
				walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
				ctx.discardedCall = previous
			} else {
				walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
			}
			applyExpressionStmtScope(scope, n, ctx)
		case *ast.NamespaceNode:
			walkStatementsForArgTypesUsing(n.Body, scope, ctx, filename, issues, observe)
		case *ast.AssignmentNode:
			walkExprForArgTypesUsing(n.Right, scope, ctx, filename, issues, observe)
			observeSemanticExpression(filename, n.Right, scope, ctx, observe)
			if observe != nil {
				assignedScope := scope.clone()
				applyAssignmentScope(assignedScope, n, ctx)
				walkExprForArgTypesUsing(n.Left, assignedScope, ctx, filename, issues, observe)
			}
			recordAssignmentTypeIssues(n, scope, ctx, filename)
			applyAssignmentScope(scope, n, ctx)
		case *ast.ReturnNode:
			applyVarDocScope(scope, n.PHPDoc, nil)
			walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
			observeSemanticExpression(filename, n.Expr, scope, ctx, observe)
		case *ast.BreakNode:
			walkExprForArgTypesUsing(n.Level, scope, ctx, filename, issues, observe)
		case *ast.ContinueNode:
			walkExprForArgTypesUsing(n.Level, scope, ctx, filename, issues, observe)
		case *ast.IfNode:
			walkExprForArgTypesUsing(n.Condition, scope, ctx, filename, issues, observe)
			thenScope := scopeForConditionTrue(scope, n.Condition, ctx)
			walkStatementsForArgTypesUsing(n.Body, thenScope, ctx, filename, issues, observe)
			elseifScopes := make([]*functionScope, len(n.ElseIfs))
			for i, elseif := range n.ElseIfs {
				walkExprForArgTypesUsing(elseif.Condition, scope, ctx, filename, issues, observe)
				elseifScopes[i] = scopeForConditionTrue(scope, elseif.Condition, ctx)
				walkStatementsForArgTypesUsing(elseif.Body, elseifScopes[i], ctx, filename, issues, observe)
			}
			var elseScope *functionScope
			if n.Else != nil {
				elseScope = scopeForConditionFalse(scope, n.Condition, ctx)
				walkStatementsForArgTypesUsing(n.Else.Body, elseScope, ctx, filename, issues, observe)
			}
			finishIfNodeScope(scope, n, thenScope, elseifScopes, elseScope, ctx)
		case *ast.BlockNode:
			walkStatementsForArgTypesUsing(n.Statements, scope.clone(), ctx, filename, issues, observe)
		case *ast.WhileNode:
			walkExprForArgTypesUsing(n.Condition, scope, ctx, filename, issues, observe)
			walkStatementsForArgTypesUsing(n.Body, scopeForConditionTrue(scope, n.Condition, ctx), ctx, filename, issues, observe)
			applyGuaranteedWhileExitAssignments(nodes[:nodeIndex], n, scope, ctx)
		case *ast.DoWhileNode:
			loopScope := scope.clone()
			walkStatementsForArgTypesUsing(n.Body, loopScope, ctx, filename, issues, observe)
			walkExprForArgTypesUsing(n.Condition, loopScope, ctx, filename, issues, observe)
		case *ast.ForNode:
			for _, expression := range n.Init {
				walkExprForArgTypesUsing(expression, scope, ctx, filename, issues, observe)
				applyExpressionScope(scope, expression, ctx)
			}
			loopScope := scope.clone()
			for _, condition := range n.Conditions {
				walkExprForArgTypesUsing(condition, loopScope, ctx, filename, issues, observe)
			}
			walkStatementsForArgTypesUsing(n.Body, loopScope, ctx, filename, issues, observe)
			for _, update := range n.Updates {
				walkExprForArgTypesUsing(update, loopScope, ctx, filename, issues, observe)
			}
		case *ast.ForeachNode:
			walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
			loopScope := scope.clone()
			applyForeachIterationTypes(loopScope, n, ctx, filename)
			walkStatementsForArgTypesUsing(n.Body, loopScope, ctx, filename, issues, observe)
			joinLoopAssignedVariables(scope, loopScope)
		case *ast.ThrowNode:
			walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
		case *ast.TryNode:
			walkStatementsForArgTypesUsing(n.Body, scope.clone(), ctx, filename, issues, observe)
			for _, catchNode := range n.Catches {
				walkStatementsForArgTypesUsing(catchNode.Body, scope.clone(), ctx, filename, issues, observe)
			}
			walkStatementsForArgTypesUsing(n.Finally, scope.clone(), ctx, filename, issues, observe)
		case *ast.SwitchNode:
			walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
			for _, switchCase := range n.Cases {
				walkExprForArgTypesUsing(switchCase.Expr, scope, ctx, filename, issues, observe)
				walkStatementsForArgTypesUsing(switchCase.Body, scope.clone(), ctx, filename, issues, observe)
			}
		}
	}
}

func scopeForConditionTrue(scope *functionScope, condition ast.Node, ctx *AnalysisContext) *functionScope {
	refined := scope.clone()
	if refined == nil {
		return nil
	}
	if applySingleInstanceofConditionScope(refined, condition, true, ctx) {
		return refined
	}
	if variable, ok := condition.(*ast.VariableNode); ok {
		if stored := refined.truthyGuard(variable.Name); stored != nil {
			applyConditionTrueScope(refined, stored, ctx)
		}
	}
	applyConditionTrueScope(refined, condition, ctx)
	return refined
}

// scopeForConditionFalse keeps branch refinements local to the expression.
// Reuse the existing guard rules rather than treating every falsy value as null.
func scopeForConditionFalse(scope *functionScope, condition ast.Node, ctx *AnalysisContext) *functionScope {
	refined := scope.clone()
	if refined == nil {
		return nil
	}
	if binary, ok := condition.(*ast.BinaryExpr); ok && (binary.Operator == "&&" || binary.Operator == "and") {
		// A false conjunction can result from a false left operand or from a
		// false right operand after the left operand was true. Join both paths.
		falseLeft := scopeForConditionFalse(scope, binary.Left, ctx)
		trueLeft := scopeForConditionTrue(scope, binary.Left, ctx)
		falseRight := scopeForConditionFalse(trueLeft, binary.Right, ctx)
		joinFallthroughVariableTypes(refined, []*functionScope{falseLeft, falseRight})
		return refined
	}
	if applySingleInstanceofConditionScope(refined, condition, false, ctx) {
		return refined
	}
	if unary, ok := condition.(*ast.UnaryExpr); ok && unary.Operator == "!" {
		return scopeForConditionTrue(scope, unary.Operand, ctx)
	}
	applyThisPropertyConditionScope(refined, condition, false, ctx)
	for name, typ := range variablesTypedWhenFalse(condition, refined, ctx) {
		if !typ.IsEmpty() {
			refined.setVariable(name, typ)
		}
	}
	for name, typ := range variablesWithoutFinalInstanceofWhenFalse(condition, refined, ctx) {
		if !typ.IsEmpty() {
			refined.setVariable(name, typ)
		}
	}
	for _, name := range variablesNonNullWhenFalse(condition) {
		if typ, ok := nonNullVariableType(refined, name); ok {
			refined.setVariable(name, typ)
		}
	}
	// `!$x instanceof T` is parsed as `(!$x) instanceof T`. When that
	// operand is false (the right-hand side of `||` / `or`), $x is T.
	for _, cond := range negatedInstanceofGuardsWhenFalse(condition) {
		if typ := typeFromInstanceofTarget(cond.target, refined); !typ.IsEmpty() {
			current := EmptyType()
			if existing, ok := refined.variable(cond.variable); ok {
				current = existing
			}
			refined.setVariable(cond.variable, refineTypeByInstanceof(current, typ))
		}
	}
	return refined
}

func applySingleInstanceofConditionScope(scope *functionScope, condition ast.Node, whenTrue bool, ctx *AnalysisContext) bool {
	parsed, ok := parseInstanceofCondition(condition)
	if !ok || scope == nil {
		return false
	}
	asserted := typeFromInstanceofTarget(parsed.target, scope)
	if asserted.IsEmpty() {
		return false
	}
	current, found := scope.variable(parsed.variable)
	conditionImpliesInstanceof := whenTrue != parsed.negated
	if conditionImpliesInstanceof {
		if !found {
			current = EmptyType()
		}
		scope.setVariable(parsed.variable, refineTypeByInstanceof(current, asserted))
		return true
	}
	className, ok := asserted.SingleClassName()
	if !ok || !found {
		return false
	}
	refined := current.withoutExactClassAlternative(className)
	if refined.String() != current.String() {
		scope.setVariable(parsed.variable, refined)
	}
	return true
}

func hasNegatedInstanceofOnConjunctiveTruePath(condition ast.Node) bool {
	if parsed, ok := parseInstanceofCondition(condition); ok {
		return parsed.negated
	}
	if binary, ok := condition.(*ast.BinaryExpr); ok && (binary.Operator == "&&" || binary.Operator == "and") {
		return hasNegatedInstanceofOnConjunctiveTruePath(binary.Left) || hasNegatedInstanceofOnConjunctiveTruePath(binary.Right)
	}
	return false
}

func variablesWithoutFinalInstanceofWhenFalse(node ast.Node, scope *functionScope, ctx *AnalysisContext) map[string]Type {
	if binary, ok := node.(*ast.BinaryExpr); ok {
		if binary.Operator == "||" || binary.Operator == "or" {
			result := variablesWithoutFinalInstanceofWhenFalse(binary.Left, scope, ctx)
			rightScope := scope
			if len(result) > 0 && scope != nil {
				rightScope = scope.clone()
				for name, typ := range result {
					rightScope.setVariable(name, typ)
				}
			}
			for name, typ := range variablesWithoutFinalInstanceofWhenFalse(binary.Right, rightScope, ctx) {
				result[name] = typ
			}
			return result
		}
	}
	instanceof, ok := node.(*ast.BinaryExpr)
	if !ok || instanceof.Operator != "instanceof" || ctx == nil || ctx.Resolver == nil {
		return map[string]Type{}
	}
	variable, ok := instanceof.Left.(*ast.VariableNode)
	if !ok {
		return map[string]Type{}
	}
	asserted := typeFromInstanceofTarget(instanceof.Right, scope)
	className, ok := asserted.SingleClassName()
	if !ok {
		return map[string]Type{}
	}
	resolved, ok := resolveClassView(ctx.Resolver, className)
	if !ok || !resolved.Final || scope == nil {
		return map[string]Type{}
	}
	current, ok := scope.variable(variable.Name)
	if !ok {
		return map[string]Type{}
	}
	refined := current.withoutResolvedFinalClass(className)
	if refined.IsEmpty() || refined.String() == current.String() {
		return map[string]Type{}
	}
	return map[string]Type{variable.Name: refined}
}

func applyConditionTrueScope(scope *functionScope, condition ast.Node, ctx *AnalysisContext) {
	if scope == nil {
		return
	}
	if assignment, ok := condition.(*ast.AssignmentNode); ok {
		applyAssignmentScope(scope, assignment, ctx)
		if left, ok := assignment.Left.(*ast.VariableNode); ok {
			if typ, ok := nonNullVariableType(scope, left.Name); ok {
				scope.setVariable(left.Name, typ)
			}
		}
		return
	}
	applyThisPropertyConditionScope(scope, condition, true, ctx)
	applyMethodExistsGuards(scope, condition)
	applyIsObjectPropertyGuards(scope, condition, ctx)
	for variableName, typ := range variablesTypedWhenTrue(condition, scope, ctx) {
		if !typ.IsEmpty() {
			scope.setVariable(variableName, typ)
		}
	}
}

type methodExistsGuard struct {
	receiverKey, method string
}

func methodReceiverGuardKey(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.VariableNode:
		if n.Name != "" && n.Name != "this" {
			return n.Name, true
		}
	case *ast.PropertyFetchNode:
		if name, ok := directThisPropertyName(n); ok {
			return "\x1fthis\x1f" + name, true
		}
		return foreignPropertyKey(n)
	}
	return "", false
}

func applyMethodExistsGuards(scope *functionScope, condition ast.Node) {
	for _, guard := range methodExistsGuards(condition) {
		scope.provideMethod(guard.receiverKey, guard.method)
	}
}

func applyIsObjectPropertyGuards(scope *functionScope, condition ast.Node, ctx *AnalysisContext) {
	for _, fetch := range isObjectPropertyGuards(condition) {
		if name, ok := directThisPropertyName(fetch); ok {
			removeNullFromThisProperty(scope, name)
			continue
		}
		stripNullFromForeignProperty(scope, fetch, ctx)
	}
}

func isObjectPropertyGuards(node ast.Node) []*ast.PropertyFetchNode {
	switch n := node.(type) {
	case *ast.BinaryExpr:
		switch n.Operator {
		case "&&", "and":
			guards := isObjectPropertyGuards(n.Left)
			return append(guards, isObjectPropertyGuards(n.Right)...)
		}
	case *ast.FunctionCallNode:
		if asciiLowerIdent(functionCallName(n)) != "is_object" || len(n.Args) != 1 {
			return nil
		}
		fetch, ok := argumentValue(n.Args[0]).(*ast.PropertyFetchNode)
		if !ok {
			return nil
		}
		return []*ast.PropertyFetchNode{fetch}
	}
	return nil
}

func methodExistsGuards(node ast.Node) []methodExistsGuard {
	switch n := node.(type) {
	case *ast.BinaryExpr:
		switch n.Operator {
		case "&&", "and":
			guards := methodExistsGuards(n.Left)
			return append(guards, methodExistsGuards(n.Right)...)
		}
	case *ast.FunctionCallNode:
		if asciiLowerIdent(functionCallName(n)) != "method_exists" || len(n.Args) < 2 {
			return nil
		}
		receiverKey, ok := methodReceiverGuardKey(argumentValue(n.Args[0]))
		if !ok {
			return nil
		}
		method, ok := stringLiteralValue(argumentValue(n.Args[1]))
		if !ok || method == "" {
			return nil
		}
		return []methodExistsGuard{{receiverKey: receiverKey, method: method}}
	}
	return nil
}

func variablesTypedWhenTrue(node ast.Node, scope *functionScope, contexts ...*AnalysisContext) map[string]Type {
	var ctx *AnalysisContext
	if len(contexts) > 0 {
		ctx = contexts[0]
	}
	if condition, ok := parseInstanceofCondition(node); ok && condition.negated && scope != nil {
		if asserted := typeFromInstanceofTarget(condition.target, scope); !asserted.IsEmpty() {
			if className, ok := asserted.SingleClassName(); ok {
				if current, found := scope.variable(condition.variable); found {
					without := current.withoutExactClassAlternative(className)
					if without.String() != current.String() {
						return map[string]Type{condition.variable: without}
					}
				}
			}
		}
	}
	switch n := node.(type) {
	case *ast.BinaryExpr:
		switch n.Operator {
		case "||", "or":
			// A true disjunction may come from either side. The right side is
			// evaluated under the left side's false refinements; only variables
			// narrowed on both successful paths can be narrowed after the OR.
			left := variablesTypedWhenTrue(n.Left, scope, ctx)
			falseLeft := variablesTypedWhenFalse(n.Left, scope, ctx)
			rightScope := scope
			if scope != nil && len(falseLeft) > 0 {
				rightScope = scope.clone()
				for name, typ := range falseLeft {
					rightScope.setVariable(name, typ)
				}
			}
			right := variablesTypedWhenTrue(n.Right, rightScope, ctx)
			joined := make(map[string]Type)
			for name, leftType := range left {
				if rightType, ok := right[name]; ok {
					joined[name] = unionInferredTypes(leftType, rightType)
				}
			}
			return joined
		case "&&", "and":
			types := variablesTypedWhenTrue(n.Left, scope, ctx)
			rightScope := scope
			if scope != nil && len(types) > 0 {
				rightScope = scope.clone()
				for name, typ := range types {
					rightScope.setVariable(name, typ)
				}
			}
			for name, typ := range variablesTypedWhenTrue(n.Right, rightScope, ctx) {
				types[name] = typ
			}
			return types
		case "instanceof":
			if variable, ok := n.Left.(*ast.VariableNode); ok {
				if asserted := typeFromInstanceofTarget(n.Right, scope); !asserted.IsEmpty() {
					current := EmptyType()
					if scope != nil {
						current, _ = scope.variable(variable.Name)
					}
					return map[string]Type{variable.Name: refineTypeByInstanceof(current, asserted)}
				}
			}
		case "==", "===":
			if name, ok := nullComparisonVariable(n.Left, n.Right); ok {
				return map[string]Type{name: ParseType("null")}
			}
			if n.Operator == "===" {
				if name, typ, ok := integerEqualityRefinement(n, scope); ok {
					return map[string]Type{name: typ}
				}
			}
			if n.Operator == "===" {
				if name, ok := emptyArrayComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("empty-array")}
				}
				if name, ok := emptyStringComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("empty-string")}
				}
				if name, value, ok := stringLiteralComparedVariable(n.Left, n.Right); ok {
					if typ, refined := refineStringLiteralComparison(scope, name, value, true); refined {
						return map[string]Type{name: typ}
					}
				}
			}
		case "!=", "!==":
			if name, ok := nullComparisonVariable(n.Left, n.Right); ok {
				if typ, ok := nonNullVariableType(scope, name); ok {
					return map[string]Type{name: typ}
				}
			}
			if n.Operator == "!==" {
				if name, typ, ok := integerInequalityRefinement(n, scope); ok {
					return map[string]Type{name: typ}
				}
			}
			if n.Operator == "!==" {
				if name, ok := emptyArrayComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("non-empty-array")}
				}
				if name, ok := emptyStringComparedVariable(n.Left, n.Right); ok {
					if typ, ok := nonEmptyStringComparisonType(scope, name); ok {
						return map[string]Type{name: typ}
					}
				}
				if name, value, ok := stringLiteralComparedVariable(n.Left, n.Right); ok {
					if typ, refined := refineStringLiteralComparison(scope, name, value, false); refined {
						return map[string]Type{name: typ}
					}
				}
			}
		case ">", ">=", "<", "<=":
			if name, typ, ok := integerComparisonRefinement(n, true, scope); ok {
				return map[string]Type{name: typ}
			}
		}
	case *ast.UnaryExpr:
		if n.Operator == "!" {
			refined := map[string]Type{}
			for _, variableName := range variablesNonNullWhenFalse(n.Operand) {
				if typ, ok := nonNullVariableType(scope, variableName); ok {
					refined[variableName] = typ
				}
			}
			return refined
		}
	case *ast.VariableNode:
		if typ, ok := nonNullVariableType(scope, n.Name); ok {
			return map[string]Type{n.Name: typ}
		}
	case *ast.PropertyFetchNode:
		return variablesTypedWhenObjectAccessTrue(n.Object, scope)
	case *ast.MethodCallNode:
		return variablesTypedWhenObjectAccessTrue(n.Object, scope)
	case *ast.FunctionCallNode:
		if variableName, typ, ok := builtinTypePredicate(n, scope); ok {
			return map[string]Type{variableName: typ}
		}
	}
	return map[string]Type{}
}

func variablesTypedWhenObjectAccessTrue(object ast.Node, scope *functionScope) map[string]Type {
	variable, ok := object.(*ast.VariableNode)
	if !ok || variable.Name == "this" {
		return map[string]Type{}
	}
	if typ, ok := nonNullVariableType(scope, variable.Name); ok {
		return map[string]Type{variable.Name: typ}
	}
	return map[string]Type{}
}

func variablesTypedWhenFalse(node ast.Node, scope *functionScope, contexts ...*AnalysisContext) map[string]Type {
	var ctx *AnalysisContext
	if len(contexts) > 0 {
		ctx = contexts[0]
	}
	switch n := node.(type) {
	case *ast.BinaryExpr:
		switch n.Operator {
		case "||", "or":
			// Both operands must be false. Refine the right operand under the
			// left operand's false-path facts before combining the result.
			types := variablesTypedWhenFalse(n.Left, scope, ctx)
			rightScope := scope
			if scope != nil && len(types) > 0 {
				rightScope = scope.clone()
				for name, typ := range types {
					rightScope.setVariable(name, typ)
				}
			}
			for name, typ := range variablesTypedWhenFalse(n.Right, rightScope, ctx) {
				types[name] = typ
			}
			return types
		case "==", "===":
			if n.Operator == "===" {
				if name, typ, ok := integerInequalityRefinement(n, scope); ok {
					return map[string]Type{name: typ}
				}
			}
			if n.Operator == "===" {
				if name, ok := emptyArrayComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("non-empty-array")}
				}
				if name, ok := emptyStringComparedVariable(n.Left, n.Right); ok {
					if typ, ok := nonEmptyStringComparisonType(scope, name); ok {
						return map[string]Type{name: typ}
					}
				}
				if name, value, ok := stringLiteralComparedVariable(n.Left, n.Right); ok {
					if typ, refined := refineStringLiteralComparison(scope, name, value, false); refined {
						return map[string]Type{name: typ}
					}
				}
			}
			if name, ok := falseComparisonVariable(n.Left, n.Right); ok {
				if typ, ok := variableWithoutBuiltin(scope, name, "false"); ok {
					return map[string]Type{name: typ}
				}
			}
		case "!=", "!==":
			if name, ok := nullComparisonVariable(n.Left, n.Right); ok {
				return map[string]Type{name: ParseType("null")}
			}
			if n.Operator == "!==" {
				if name, typ, ok := integerEqualityRefinement(n, scope); ok {
					return map[string]Type{name: typ}
				}
			}
			if n.Operator == "!==" {
				if name, ok := emptyArrayComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("empty-array")}
				}
				if name, ok := emptyStringComparedVariable(n.Left, n.Right); ok {
					return map[string]Type{name: ParseType("empty-string")}
				}
				if name, value, ok := stringLiteralComparedVariable(n.Left, n.Right); ok {
					if typ, refined := refineStringLiteralComparison(scope, name, value, true); refined {
						return map[string]Type{name: typ}
					}
				}
			}
		case ">", ">=", "<", "<=":
			if name, typ, ok := integerComparisonRefinement(n, false, scope); ok {
				return map[string]Type{name: typ}
			}
		}
	case *ast.UnaryExpr:
		if n.Operator == "!" {
			return variablesTypedWhenTrue(n.Operand, scope, ctx)
		}
	case *ast.FunctionCallNode:
		if variableName, asserted, ok := builtinTypePredicate(n, scope); ok && asserted.hasBuiltin("string") {
			if current, found := scope.variable(variableName); found && current.hasBuiltin("string") {
				if refined, remains := variableWithoutBuiltin(scope, variableName, "string"); remains {
					return map[string]Type{variableName: refined}
				}
			}
		}
	}
	return map[string]Type{}
}

func integerComparisonRefinement(node *ast.BinaryExpr, whenTrue bool, scope *functionScope) (string, Type, bool) {
	if node == nil || scope == nil {
		return "", EmptyType(), false
	}
	variable, ok := node.Left.(*ast.VariableNode)
	operator := node.Operator
	valueNode := node.Right
	if !ok {
		variable, ok = node.Right.(*ast.VariableNode)
		valueNode = node.Left
		switch operator {
		case ">":
			operator = "<"
		case ">=":
			operator = "<="
		case "<":
			operator = ">"
		case "<=":
			operator = ">="
		}
	}
	if !ok {
		return "", EmptyType(), false
	}
	value, ok := integerLiteralValue(valueNode)
	if !ok {
		return "", EmptyType(), false
	}
	current, ok := scope.variable(variable.Name)
	if !ok || len(current.atoms) != 1 {
		return "", EmptyType(), false
	}
	var currentAtom typeAtom
	for _, atom := range current.sortedAtoms() {
		currentAtom = atom
	}
	currentInterval, ok := integerAtomInterval(currentAtom)
	if !ok {
		return "", EmptyType(), false
	}
	targetInterval, ok := integerComparisonInterval(operator, value, whenTrue)
	if !ok {
		return "", EmptyType(), false
	}
	refined, intersects := intersectIntegerIntervals(currentInterval, targetInterval)
	if !intersects {
		return "", EmptyType(), false
	}
	return variable.Name, typeFromIntegerInterval(refined), true
}

// integerEqualityRefinement narrows the equality branch of a strict integer
// comparison to its literal value. Loose comparisons are intentionally left
// alone because PHP's coercion rules can make them true for non-integer types.
func integerEqualityRefinement(node *ast.BinaryExpr, scope *functionScope) (string, Type, bool) {
	if node == nil || scope == nil || (node.Operator != "===" && node.Operator != "!==") {
		return "", EmptyType(), false
	}
	variable, ok := node.Left.(*ast.VariableNode)
	literal := node.Right
	if !ok {
		variable, ok = node.Right.(*ast.VariableNode)
		literal = node.Left
	}
	if !ok {
		return "", EmptyType(), false
	}
	value, ok := integerLiteralValue(literal)
	if !ok {
		return "", EmptyType(), false
	}
	current, ok := scope.variable(variable.Name)
	if !ok {
		return "", EmptyType(), false
	}
	for _, atom := range current.sortedAtoms() {
		interval, integer := integerAtomInterval(atom)
		if !integer {
			continue
		}
		if (interval.lowerUnbounded || value >= interval.lower) && (interval.upperUnbounded || value <= interval.upper) {
			return variable.Name, ParseType(strconv.FormatInt(value, 10)), true
		}
	}
	return "", EmptyType(), false
}

// integerInequalityRefinement removes a strict integer comparison literal from
// the current integer range. An interior exclusion is represented as a union
// of the ranges on either side of the literal.
func integerInequalityRefinement(node *ast.BinaryExpr, scope *functionScope) (string, Type, bool) {
	if node == nil || scope == nil || (node.Operator != "===" && node.Operator != "!==") {
		return "", EmptyType(), false
	}
	variable, ok := node.Left.(*ast.VariableNode)
	literal := node.Right
	if !ok {
		variable, ok = node.Right.(*ast.VariableNode)
		literal = node.Left
	}
	if !ok {
		return "", EmptyType(), false
	}
	value, ok := integerLiteralValue(literal)
	if !ok {
		return "", EmptyType(), false
	}
	current, ok := scope.variable(variable.Name)
	if !ok || len(current.atoms) != 1 {
		return "", EmptyType(), false
	}
	var atom typeAtom
	for _, candidate := range current.sortedAtoms() {
		atom = candidate
	}
	interval, ok := integerAtomInterval(atom)
	if !ok {
		return "", EmptyType(), false
	}
	const maxInt64 = int64(1<<63 - 1)
	const minInt64 = -1 << 63
	if (!interval.lowerUnbounded && value < interval.lower) || (!interval.upperUnbounded && value > interval.upper) {
		return "", EmptyType(), false
	}

	var narrowed []Type
	if (interval.lowerUnbounded && value > minInt64) || (!interval.lowerUnbounded && value > interval.lower) {
		lower := interval
		lower.upper = value - 1
		lower.upperUnbounded = false
		lower.upperText = strconv.FormatInt(lower.upper, 10)
		narrowed = append(narrowed, typeFromIntegerInterval(lower))
	}
	if (interval.upperUnbounded && value < maxInt64) || (!interval.upperUnbounded && value < interval.upper) {
		upper := interval
		upper.lower = value + 1
		upper.lowerUnbounded = false
		upper.lowerText = strconv.FormatInt(upper.lower, 10)
		narrowed = append(narrowed, typeFromIntegerInterval(upper))
	}
	if len(narrowed) == 1 {
		return variable.Name, narrowed[0], true
	}
	if len(narrowed) == 2 {
		return variable.Name, ParseType(narrowed[0].String() + "|" + narrowed[1].String()), true
	}
	return "", EmptyType(), false
}

func integerComparisonInterval(operator string, value int64, whenTrue bool) (integerInterval, bool) {
	const maxInt64 = int64(1<<63 - 1)
	const minInt64 = -1 << 63
	interval := integerInterval{lowerUnbounded: true, upperUnbounded: true, lowerText: "min", upperText: "max"}
	setLower := func(bound int64) {
		interval.lower, interval.lowerUnbounded = bound, false
		interval.lowerText = strconv.FormatInt(bound, 10)
	}
	setUpper := func(bound int64) {
		interval.upper, interval.upperUnbounded = bound, false
		interval.upperText = strconv.FormatInt(bound, 10)
	}
	switch operator {
	case ">":
		if whenTrue {
			if value == maxInt64 {
				return integerInterval{}, false
			}
			setLower(value + 1)
		} else {
			setUpper(value)
		}
	case ">=":
		if whenTrue {
			setLower(value)
		} else {
			if value == minInt64 {
				return integerInterval{}, false
			}
			setUpper(value - 1)
		}
	case "<":
		if whenTrue {
			if value == minInt64 {
				return integerInterval{}, false
			}
			setUpper(value - 1)
		} else {
			setLower(value)
		}
	case "<=":
		if whenTrue {
			setUpper(value)
		} else {
			if value == maxInt64 {
				return integerInterval{}, false
			}
			setLower(value + 1)
		}
	default:
		return integerInterval{}, false
	}
	return interval, true
}

func intersectIntegerIntervals(left, right integerInterval) (integerInterval, bool) {
	result := integerInterval{lowerUnbounded: true, upperUnbounded: true, lowerText: "min", upperText: "max"}
	switch {
	case left.lowerUnbounded:
		result.lower, result.lowerUnbounded, result.lowerText = right.lower, right.lowerUnbounded, right.lowerText
	case right.lowerUnbounded:
		result.lower, result.lowerUnbounded, result.lowerText = left.lower, left.lowerUnbounded, left.lowerText
	case left.lower >= right.lower:
		result.lower, result.lowerUnbounded, result.lowerText = left.lower, false, left.lowerText
	default:
		result.lower, result.lowerUnbounded, result.lowerText = right.lower, false, right.lowerText
	}
	switch {
	case left.upperUnbounded:
		result.upper, result.upperUnbounded, result.upperText = right.upper, right.upperUnbounded, right.upperText
	case right.upperUnbounded:
		result.upper, result.upperUnbounded, result.upperText = left.upper, left.upperUnbounded, left.upperText
	case left.upper <= right.upper:
		result.upper, result.upperUnbounded, result.upperText = left.upper, false, left.upperText
	default:
		result.upper, result.upperUnbounded, result.upperText = right.upper, false, right.upperText
	}
	if !result.lowerUnbounded && !result.upperUnbounded && result.lower > result.upper {
		return integerInterval{}, false
	}
	return result, true
}

func typeFromIntegerInterval(interval integerInterval) Type {
	if !interval.lowerUnbounded && !interval.upperUnbounded && interval.lower == interval.upper {
		return ParseType(strconv.FormatInt(interval.lower, 10))
	}
	return ParseType("int<" + interval.lowerText + "," + interval.upperText + ">")
}

func integerLiteralValue(node ast.Node) (int64, bool) {
	switch literal := node.(type) {
	case *ast.IntegerLiteral:
		return literal.Value, true
	case *ast.IntegerNode:
		return literal.Value, true
	case *ast.UnaryExpr:
		if literal.Operator == "-" {
			value, ok := integerLiteralValue(literal.Operand)
			if !ok || value == -1<<63 {
				return 0, false
			}
			return -value, true
		}
	}
	return 0, false
}

func emptyArrayComparedVariable(left, right ast.Node) (string, bool) {
	if variable, ok := left.(*ast.VariableNode); ok {
		if array, ok := right.(*ast.ArrayNode); ok && array != nil && len(array.Elements) == 0 {
			return variable.Name, true
		}
	}
	if variable, ok := right.(*ast.VariableNode); ok {
		if array, ok := left.(*ast.ArrayNode); ok && array != nil && len(array.Elements) == 0 {
			return variable.Name, true
		}
	}
	return "", false
}

func emptyStringComparedVariable(left, right ast.Node) (string, bool) {
	if variable, ok := left.(*ast.VariableNode); ok {
		if value, literal := stringLiteralValue(argumentValue(right)); literal && value == "" {
			return variable.Name, true
		}
	}
	if variable, ok := right.(*ast.VariableNode); ok {
		if value, literal := stringLiteralValue(argumentValue(left)); literal && value == "" {
			return variable.Name, true
		}
	}
	return "", false
}

func stringLiteralComparedVariable(left, right ast.Node) (string, string, bool) {
	if variable, ok := left.(*ast.VariableNode); ok {
		if value, literal := stringLiteralValue(argumentValue(right)); literal {
			return variable.Name, value, true
		}
	}
	if variable, ok := right.(*ast.VariableNode); ok {
		if value, literal := stringLiteralValue(argumentValue(left)); literal {
			return variable.Name, value, true
		}
	}
	return "", "", false
}

func refineStringLiteralComparison(scope *functionScope, variableName, value string, equal bool) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	current, ok := scope.variable(variableName)
	if !ok || current.IsEmpty() {
		return EmptyType(), false
	}
	literal := ParseType(quotePHPDocStringLiteral(value))
	if equal {
		if !current.AcceptsWithContext(literal, scope, nil) {
			return EmptyType(), false
		}
		return literal, true
	}
	var remaining []Type
	for _, atom := range current.sortedAtoms() {
		atomValue, isLiteral := stringLiteralAtomValue(atom)
		if !isLiteral {
			return EmptyType(), false
		}
		if atomValue != value {
			remaining = append(remaining, ParseType(atom.display))
		}
	}
	if len(remaining) == len(current.atoms) {
		return current, true
	}
	if len(remaining) == 0 {
		return ParseType("never"), true
	}
	return unionInferredTypes(remaining...), true
}

func nonEmptyStringComparisonType(scope *functionScope, name string) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	current, ok := scope.variable(name)
	if !ok || !current.hasBuiltin("string") {
		return EmptyType(), false
	}
	return current.replacingBuiltin("string", "non-empty-string"), true
}

func nonNullVariableType(scope *functionScope, variableName string) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	current, ok := scope.variable(variableName)
	if !ok {
		return EmptyType(), false
	}
	refined := current.withoutBuiltin("null").withoutBuiltin("false")
	if refined.IsEmpty() {
		if current.hasBuiltin("null") || current.hasBuiltin("false") {
			return MixedType(), true
		}
		return EmptyType(), false
	}
	return refined, true
}

func variableWithoutBuiltin(scope *functionScope, variableName, builtin string) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	current, ok := scope.variable(variableName)
	if !ok {
		return EmptyType(), false
	}
	refined := current.withoutBuiltin(builtin)
	if refined.IsEmpty() {
		return EmptyType(), false
	}
	return refined, true
}

func builtinTypePredicate(call *ast.FunctionCallNode, scope *functionScope) (string, Type, bool) {
	if call == nil || len(call.Args) != 1 {
		return "", EmptyType(), false
	}

	nameNode, ok := call.Name.(*ast.IdentifierNode)
	if !ok {
		return "", EmptyType(), false
	}

	variable, ok := argumentValue(call.Args[0]).(*ast.VariableNode)
	if !ok {
		return "", EmptyType(), false
	}

	name := strings.TrimLeft(nameNode.Value, "\\")
	if idx := strings.LastIndex(name, "\\"); idx != -1 {
		name = name[idx+1:]
	}

	switch asciiLowerIdent(name) {
	case "is_string":
		return variable.Name, ParseType("string"), true
	case "is_int", "is_integer", "is_long":
		return variable.Name, ParseType("int"), true
	case "is_float", "is_double", "is_real":
		return variable.Name, ParseType("float"), true
	case "is_bool":
		return variable.Name, ParseType("bool"), true
	case "is_array":
		return variable.Name, ParseType("array"), true
	case "is_resource":
		return variable.Name, ParseType("resource"), true
	case "is_numeric":
		if scope != nil {
			if current, found := scope.variable(variable.Name); found && typeCanNarrowToNumericString(current) {
				return variable.Name, ParseType("numeric-string"), true
			}
		}
		return variable.Name, ParseType("int|float|numeric-string"), true
	case "is_object":
		return variable.Name, ParseType("object"), true
	case "is_null":
		return variable.Name, ParseType("null"), true
	}

	return "", EmptyType(), false
}

func typeCanNarrowToNumericString(typ Type) bool {
	if len(typ.atoms) == 0 {
		return false
	}
	hasString := false
	for _, atom := range typ.atoms {
		if atom.key == "null" || atom.key == "false" {
			continue
		}
		if atom.key == "string" || isStringRefinement(atom.key) || strings.HasPrefix(atom.key, "string-literal:") {
			hasString = true
			continue
		}
		return false
	}
	return hasString
}

func typeFromInstanceofTarget(node ast.Node, scope *functionScope) Type {
	identifier, ok := node.(*ast.IdentifierNode)
	if !ok {
		return EmptyType()
	}
	className := identifier.Value
	if scope != nil {
		className = scope.typeCtx.resolveClassLike(className)
	}
	return ClassType(className)
}

func finishIfNodeScope(scope *functionScope, node *ast.IfNode, thenScope *functionScope, elseifScopes []*functionScope, elseScope *functionScope, ctx *AnalysisContext) {
	applyTerminatingIfFalseScope(scope, node, ctx)
	applyIfElseJoinScope(scope, node, thenScope, elseifScopes, elseScope, ctx)
	applyLazyInitPropertyScope(scope, node, ctx)
	applyFalsyInitVariableScope(scope, node, thenScope, ctx)
}

func applyIfElseJoinScope(scope *functionScope, node *ast.IfNode, thenScope *functionScope, elseifScopes []*functionScope, elseScope *functionScope, ctx *AnalysisContext) {
	if scope == nil || node == nil {
		return
	}
	if node.Else == nil && len(node.ElseIfs) == 0 {
		falsePathAssignment := false
		for name := range variablesTypedWhenFalse(node.Condition, scope, ctx) {
			if bodyAssignsVariable(node.Body, name) {
				falsePathAssignment = true
				break
			}
		}
		if !statementsExitCurrentBlockWithContext(node.Body, scope, ctx) && (len(variablesWithoutFinalInstanceofWhenFalse(node.Condition, scope, ctx)) > 0 || hasNegatedInstanceofOnConjunctiveTruePath(node.Condition) || falsePathAssignment) {
			falseScope := scopeForConditionFalse(scope, node.Condition, ctx)
			joinFallthroughVariableTypes(scope, []*functionScope{thenScope, falseScope})
		}
		return
	}
	if node.Else == nil {
		return
	}
	var fallthroughs []*functionScope
	if !statementsTerminateWithContext(node.Body, scope, ctx) {
		fallthroughs = append(fallthroughs, thenScope)
	}
	for i, elseif := range node.ElseIfs {
		if statementsTerminateWithContext(elseif.Body, scope, ctx) {
			continue
		}
		if i < len(elseifScopes) {
			fallthroughs = append(fallthroughs, elseifScopes[i])
		}
	}
	if !statementsTerminateWithContext(node.Else.Body, scope, ctx) {
		fallthroughs = append(fallthroughs, elseScope)
	}
	joinFallthroughVariableTypes(scope, fallthroughs)
}

func joinFallthroughVariableTypes(outer *functionScope, fallthroughs []*functionScope) {
	if outer == nil || len(fallthroughs) == 0 {
		return
	}
	names := map[string]struct{}{}
	for _, branch := range fallthroughs {
		collectOwnedVariableNames(branch, names)
	}
	for name := range names {
		var joined Type
		found := false
		all := true
		for _, branch := range fallthroughs {
			if branch == nil {
				all = false
				continue
			}
			typ, ok := branch.variable(name)
			if !ok {
				all = false
				continue
			}
			if !found {
				joined = typ
				found = true
				continue
			}
			joined = unionInferredTypes(joined, typ)
		}
		if !found {
			continue
		}
		if !all {
			if outerType, ok := outer.variable(name); ok {
				joined = unionInferredTypes(joined, outerType)
			}
		}
		joined = widenJoinedIntegerType(joined)
		if !joined.IsEmpty() {
			outer.setVariable(name, joined)
		}
	}
}

// widenJoinedIntegerType forms the smallest integer interval covering the
// integer alternatives at a control-flow join. It leaves mixed unions intact.
func widenJoinedIntegerType(typ Type) Type {
	if typ.IsEmpty() {
		return typ
	}
	atoms := typ.sortedAtoms()
	var lower, upper int64
	lowerUnbounded, upperUnbounded := false, false
	for i, atom := range atoms {
		interval, ok := integerAtomInterval(atom)
		if !ok {
			return typ
		}
		if i == 0 {
			lower, upper = interval.lower, interval.upper
			lowerUnbounded, upperUnbounded = interval.lowerUnbounded, interval.upperUnbounded
			continue
		}
		if interval.lowerUnbounded || (!lowerUnbounded && interval.lower < lower) {
			lower, lowerUnbounded = interval.lower, interval.lowerUnbounded
		}
		if interval.upperUnbounded || (!upperUnbounded && interval.upper > upper) {
			upper, upperUnbounded = interval.upper, interval.upperUnbounded
		}
	}
	if lowerUnbounded && upperUnbounded {
		return ParseType("int")
	}
	lowerText, upperText := strconv.FormatInt(lower, 10), strconv.FormatInt(upper, 10)
	if lowerUnbounded {
		lowerText = "min"
	}
	if upperUnbounded {
		upperText = "max"
	}
	return ParseType("int<" + lowerText + "," + upperText + ">")
}

func collectOwnedVariableNames(scope *functionScope, names map[string]struct{}) {
	if scope == nil || names == nil || scope.variables == nil || !scope.variablesOwned {
		return
	}
	layer := scope.variables
	if layer.hasOne && layer.name != "" {
		names[layer.name] = struct{}{}
	}
	for name := range layer.values {
		if name != "" {
			names[name] = struct{}{}
		}
	}
}

func applyTerminatingIfFalseScope(scope *functionScope, node *ast.IfNode, ctx *AnalysisContext) {
	if scope == nil || node == nil || node.Else != nil || len(node.ElseIfs) > 0 {
		return
	}
	if !statementsExitCurrentBlockWithContext(node.Body, scope, ctx) {
		return
	}
	applyThisPropertyConditionScope(scope, node.Condition, false, ctx)
	// Strip null from variables that are non-null when the condition is false
	// (e.g. `if ($x === null) { return; }` → $x is non-null after).
	for _, variableName := range variablesNonNullWhenFalse(node.Condition) {
		current, ok := scope.variable(variableName)
		if !ok {
			continue
		}
		refined := current.withoutBuiltin("null")
		if !refined.IsEmpty() {
			scope.setVariable(variableName, refined)
		}
	}
	// When a negated instanceof guard terminates (return/throw/fail), later
	// statements see the asserted class. This covers `!($x instanceof T)`,
	// PHP's unparenthesized `!$x instanceof T`, and `||` combinations of those
	// checks (false means every operand is false).
	for _, cond := range negatedInstanceofGuardsWhenFalse(node.Condition) {
		if typ := typeFromInstanceofTarget(cond.target, scope); !typ.IsEmpty() {
			current := EmptyType()
			if existing, ok := scope.variable(cond.variable); ok {
				current = existing
			}
			scope.setVariable(cond.variable, refineTypeByInstanceof(current, typ))
		}
	}
	for variableName, typ := range variablesTypedWhenFalse(node.Condition, scope, ctx) {
		if !typ.IsEmpty() {
			scope.setVariable(variableName, typ)
		}
	}
}

func statementsExitCurrentBlock(stmts []ast.Node) bool {
	if statementsTerminate(stmts) {
		return true
	}
	if len(stmts) == 0 {
		return false
	}
	for _, stmt := range stmts {
		if exitsCurrentBlock(stmt) {
			return true
		}
	}
	return false
}

func exitsCurrentBlock(node ast.Node) bool {
	if isTerminatingStatement(node) {
		return true
	}
	switch n := node.(type) {
	case *ast.ExpressionStmt:
		return exitsCurrentBlock(n.Expr)
	case *ast.IdentifierNode:
		keyword := asciiLowerIdent(n.Value)
		return keyword == "break" || keyword == "continue"
	case *ast.IfNode:
		if n.Else == nil {
			return false
		}
		if !statementsExitCurrentBlock(n.Body) {
			return false
		}
		for _, elseif := range n.ElseIfs {
			if !statementsExitCurrentBlock(elseif.Body) {
				return false
			}
		}
		return statementsExitCurrentBlock(n.Else.Body)
	}
	return false
}

func variablesNonNullWhenFalse(node ast.Node) []string {
	switch n := node.(type) {
	case *ast.BinaryExpr:
		switch n.Operator {
		case "||", "or":
			left := variablesNonNullWhenFalse(n.Left)
			return append(left, variablesNonNullWhenFalse(n.Right)...)
		case "==", "===":
			if name, ok := nullComparisonVariable(n.Left, n.Right); ok {
				return []string{name}
			}
		}
	case *ast.UnaryExpr:
		if n.Operator == "!" {
			if variable, ok := n.Operand.(*ast.VariableNode); ok {
				return []string{variable.Name}
			}
		}
	case *ast.FunctionCallNode:
		if variableName, typ, ok := builtinTypePredicate(n, nil); ok && typ.hasBuiltin("null") {
			return []string{variableName}
		}
	}
	return nil
}

func nullComparisonVariable(left, right ast.Node) (string, bool) {
	if isNullLiteral(left) {
		if variable, ok := right.(*ast.VariableNode); ok {
			return variable.Name, true
		}
	}
	if isNullLiteral(right) {
		if variable, ok := left.(*ast.VariableNode); ok {
			return variable.Name, true
		}
	}
	return "", false
}

func isNullLiteral(node ast.Node) bool {
	switch node.(type) {
	case *ast.NullLiteral, *ast.NullNode:
		return true
	default:
		return false
	}
}

// nullComparisonProperty returns the property name when the expression is
// `null === $this->prop` or `$this->prop === null` (using == or ===).
func nullComparisonProperty(node ast.Node) (string, bool) {
	binary, ok := node.(*ast.BinaryExpr)
	if !ok {
		return "", false
	}
	if binary.Operator != "==" && binary.Operator != "===" {
		return "", false
	}
	check := func(maybeNull, maybeExpr ast.Node) (string, bool) {
		if !isNullLiteral(maybeNull) {
			return "", false
		}
		prop, ok := maybeExpr.(*ast.PropertyFetchNode)
		if !ok {
			return "", false
		}
		obj, ok := prop.Object.(*ast.VariableNode)
		if !ok || obj.Name != "this" {
			return "", false
		}
		return prop.Property, true
	}
	if name, ok := check(binary.Left, binary.Right); ok {
		return name, true
	}
	return check(binary.Right, binary.Left)
}

// bodyAssignsToThisProperty returns true when any top-level statement in body
// is an assignment to $this-><propertyName>.
func bodyAssignsToThisProperty(body []ast.Node, propertyName string) bool {
	for _, stmt := range body {
		var assignment *ast.AssignmentNode
		switch n := stmt.(type) {
		case *ast.AssignmentNode:
			assignment = n
		case *ast.ExpressionStmt:
			a, ok := n.Expr.(*ast.AssignmentNode)
			if !ok {
				continue
			}
			assignment = a
		default:
			continue
		}
		prop, ok := assignment.Left.(*ast.PropertyFetchNode)
		if !ok {
			continue
		}
		obj, ok := prop.Object.(*ast.VariableNode)
		if ok && obj.Name == "this" && strings.EqualFold(prop.Property, propertyName) {
			return true
		}
	}
	return false
}

func bodyAssignsVariable(body []ast.Node, variableName string) bool {
	if variableName == "" {
		return false
	}
	for _, stmt := range body {
		var assignment *ast.AssignmentNode
		switch n := stmt.(type) {
		case *ast.AssignmentNode:
			assignment = n
		case *ast.ExpressionStmt:
			a, ok := n.Expr.(*ast.AssignmentNode)
			if !ok {
				continue
			}
			assignment = a
		default:
			continue
		}
		variable, ok := assignment.Left.(*ast.VariableNode)
		if ok && variable.Name == variableName {
			return true
		}
	}
	return false
}

func falsyInitGuardVariable(condition ast.Node) (string, bool) {
	switch n := condition.(type) {
	case *ast.UnaryExpr:
		if n.Operator == "!" {
			if variable, ok := n.Operand.(*ast.VariableNode); ok {
				return variable.Name, true
			}
		}
	case *ast.BinaryExpr:
		if n.Operator == "==" || n.Operator == "===" {
			if name, ok := nullComparisonVariable(n.Left, n.Right); ok {
				return name, true
			}
			if name, ok := falseComparisonVariable(n.Left, n.Right); ok {
				return name, true
			}
		}
	}
	return "", false
}

func falseComparisonVariable(left, right ast.Node) (string, bool) {
	if isFalseLiteral(left) {
		if variable, ok := right.(*ast.VariableNode); ok {
			return variable.Name, true
		}
	}
	if isFalseLiteral(right) {
		if variable, ok := left.(*ast.VariableNode); ok {
			return variable.Name, true
		}
	}
	return "", false
}

func isFalseLiteral(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.BooleanLiteral:
		return !n.Value
	case *ast.BooleanNode:
		return !n.Value
	default:
		return false
	}
}

// applyFalsyInitVariableScope handles `if (!$x) { $x = ...; }` and
// `if ($x === false) { $x = ...; }` without an else. After the block both
// the assigned then-branch and the implicit else (condition false) are
// joined, so later statements see the filled-in type.
func applyFalsyInitVariableScope(scope *functionScope, node *ast.IfNode, thenScope *functionScope, ctx *AnalysisContext) {
	if scope == nil || node == nil || thenScope == nil || node.Else != nil || len(node.ElseIfs) > 0 {
		return
	}
	if statementsTerminate(node.Body) {
		return
	}
	name, ok := falsyInitGuardVariable(node.Condition)
	if !ok || !bodyAssignsVariable(node.Body, name) {
		return
	}
	thenType, thenOK := thenScope.variable(name)
	elseTypes := variablesTypedWhenFalse(node.Condition, scope, ctx)
	elseType, elseOK := elseTypes[name]
	if !elseOK {
		elseType, elseOK = nonNullVariableType(scope, name)
	}
	if !thenOK && !elseOK {
		return
	}
	joined := thenType
	if thenOK && elseOK {
		joined = unionInferredTypes(thenType, elseType)
	} else if elseOK {
		joined = elseType
	}
	if !joined.IsEmpty() {
		scope.setVariable(name, joined)
	}
}

// applyLazyInitPropertyScope handles the lazy-initialisation pattern:
//
//	if (null === $this->prop) { $this->prop = ...; }
//
// After such a block the property is guaranteed non-null regardless of which
// branch executed, so null is stripped from the property type in the outer scope.
func applyLazyInitPropertyScope(scope *functionScope, node *ast.IfNode, ctx *AnalysisContext) {
	if scope == nil || node == nil || node.Else != nil || len(node.ElseIfs) > 0 {
		return
	}
	if statementsTerminate(node.Body) {
		return
	}
	propertyName, ok := nullComparisonProperty(node.Condition)
	if !ok {
		return
	}
	if !bodyAssignsToThisProperty(node.Body, propertyName) {
		return
	}
	current, hasCurrent := scope.property(propertyName)
	if !hasCurrent {
		if declType, ok := scope.propertyDecls[propertyName]; ok {
			current = declType
		}
	}
	refined := current.withoutBuiltin("null")
	if !refined.IsEmpty() {
		scope.setProperty(propertyName, refined)
	}
}

func walkExprForArgTypesUsing(node ast.Node, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue, observe semanticExpressionObserver) {
	if node == nil {
		return
	}

	switch n := node.(type) {
	case *ast.StringLiteral, *ast.InterpolatedStringLiteral, *ast.StringNode,
		*ast.IntegerLiteral, *ast.IntegerNode,
		*ast.FloatLiteral, *ast.FloatNode,
		*ast.BooleanLiteral, *ast.BooleanNode,
		*ast.NullLiteral, *ast.NullNode,
		*ast.VariableNode:
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.MethodCallNode:
		if issues != nil {
			checkMethodCallArgTypes(n, scope, ctx, filename, issues)
		}
		if ctx != nil && ctx.argCountSink != nil {
			checkMethodCallArgCount(n, scope, ctx, filename, ctx.argCountSink)
		}
		observeArgumentExpressions(n.Args, scope, ctx, filename, observe)
		walkExprForArgTypesUsing(n.Object, scope, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n.Object, scope, ctx, observe)
		for _, arg := range n.Args {
			walkExprForArgTypesUsing(argumentValue(arg), scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
		appendDeprecatedCallFromExpr(filename, n, scope, ctx)
	case *ast.FunctionCallNode:
		if issues != nil {
			checkFunctionCallArgTypes(n, scope, ctx, filename, issues)
		}
		observeArgumentExpressions(n.Args, scope, ctx, filename, observe)
		walkExprForArgTypesUsing(n.Name, scope, ctx, filename, issues, observe)
		for _, arg := range n.Args {
			walkExprForArgTypesUsing(argumentValue(arg), scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
		appendDeprecatedCallFromExpr(filename, n, scope, ctx)
	case *ast.AssignmentNode:
		walkExprForArgTypesUsing(n.Right, scope, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n.Right, scope, ctx, observe)
		if observe != nil {
			assignedScope := scope.clone()
			applyAssignmentScope(assignedScope, n, ctx)
			walkExprForArgTypesUsing(n.Left, assignedScope, ctx, filename, issues, observe)
		} else if ctx != nil && ctx.deprecatedCallSink != nil {
			assignedScope := scope.clone()
			applyAssignmentScope(assignedScope, n, ctx)
			walkExprForArgTypesUsing(n.Left, assignedScope, ctx, filename, nil, observe)
		}
		recordAssignmentTypeIssues(n, scope, ctx, filename)
	case *ast.PropertyFetchNode:
		walkExprForArgTypesUsing(n.Object, scope, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n.Object, scope, ctx, observe)
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.BinaryExpr:
		walkExprForArgTypesUsing(n.Left, scope, ctx, filename, issues, observe)
		switch n.Operator {
		case "&&", "and":
			walkExprForArgTypesUsing(n.Right, scopeForConditionTrue(scope, n.Left, ctx), ctx, filename, issues, observe)
		case "||", "or":
			walkExprForArgTypesUsing(n.Right, scopeForConditionFalse(scope, n.Left, ctx), ctx, filename, issues, observe)
		default:
			walkExprForArgTypesUsing(n.Right, scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
		recordBinaryOpIssue(n, scope, ctx, filename)
	case *ast.ConcatNode:
		for _, part := range n.Parts {
			walkExprForArgTypesUsing(part, scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.TernaryExpr:
		walkExprForArgTypesUsing(n.Condition, scope, ctx, filename, issues, observe)
		walkExprForArgTypesUsing(n.IfTrue, scopeForConditionTrue(scope, n.Condition, ctx), ctx, filename, issues, observe)
		walkExprForArgTypesUsing(n.IfFalse, scopeForConditionFalse(scope, n.Condition, ctx), ctx, filename, issues, observe)
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.NewNode:
		if issues != nil {
			checkNewArgTypes(n, scope, ctx, filename, issues)
		}
		if ctx != nil && ctx.argCountSink != nil {
			checkNewArgCount(n, scope, ctx, filename, ctx.argCountSink)
		}
		observeArgumentExpressions(n.Args, scope, ctx, filename, observe)
		walkExprForArgTypesUsing(n.ClassExpr, scope, ctx, filename, issues, observe)
		for _, arg := range n.Args {
			walkExprForArgTypesUsing(argumentValue(arg), scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.NamedArgumentNode:
		walkExprForArgTypesUsing(n.Value, scope, ctx, filename, issues, observe)
	case *ast.UnpackedArgumentNode:
		walkExprForArgTypesUsing(n.Expr, scope, ctx, filename, issues, observe)
	case *ast.UnaryExpr:
		walkExprForArgTypesUsing(n.Operand, scope, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.ArrayNode:
		for _, child := range n.Elements {
			walkExprForArgTypesUsing(child, scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.ArrayItemNode:
		walkExprForArgTypesUsing(n.Key, scope, ctx, filename, issues, observe)
		walkExprForArgTypesUsing(n.Value, scope, ctx, filename, issues, observe)
	case *ast.ArrayAccessNode:
		walkExprForArgTypesUsing(n.Var, scope, ctx, filename, issues, observe)
		walkExprForArgTypesUsing(n.Index, scope, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.MatchNode:
		walkExprForArgTypesUsing(n.Condition, scope, ctx, filename, issues, observe)
		for _, arm := range n.Arms {
			for _, condition := range arm.Conditions {
				walkExprForArgTypesUsing(condition, scope, ctx, filename, issues, observe)
			}
			walkExprForArgTypesUsing(arm.Body, scope, ctx, filename, issues, observe)
		}
		observeSemanticExpression(filename, n, scope, ctx, observe)
	case *ast.ArrowFunctionNode:
		local := callableExpressionScope(n, scope, ctx)
		walkExprForArgTypesUsing(n.Expr, local, ctx, filename, issues, observe)
		observeSemanticExpression(filename, n, scope, ctx, observe)
	}
}

func observeArgumentExpressions(args []ast.Node, scope *functionScope, ctx *AnalysisContext, filename string, observe semanticExpressionObserver) {
	for _, arg := range args {
		observeSemanticExpression(filename, argumentValue(arg), scope, ctx, observe)
	}
}

func observeSemanticExpression(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext, observe semanticExpressionObserver) {
	if observe != nil && expr != nil {
		observe(filename, expr, scope, ctx)
	}
}

func checkMethodCallArgTypes(call *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue) {
	if call == nil || len(call.Args) == 0 {
		return
	}
	method, ok := resolveMethodForCall(call, scope, ctx, filename)
	if !ok || len(method.Params) == 0 {
		return
	}
	checkResolvedCallArgTypes(fmt.Sprintf("Method %s", method.Name), method, call.Args, scope, ctx, filename, issues, methodCalleeClass(method, call, scope, ctx, filename))
}

func checkFunctionCallArgTypes(call *ast.FunctionCallNode, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue) {
	if call == nil || len(call.Args) == 0 {
		return
	}
	if variable, ok := call.Name.(*ast.VariableNode); ok && scope != nil {
		params := scope.callableSignatures[variable.Name].params
		if len(params) > 0 {
			checkResolvedCallArgTypes("Callable", ResolvedMethod{Name: variable.Name, Params: params}, call.Args, scope, ctx, filename, issues, "")
		}
		return
	}
	if ctx == nil || ctx.Resolver == nil {
		return
	}
	name := functionCallName(call)
	if name == "" {
		return
	}
	var typeCtx FileTypeContext
	if scope != nil {
		typeCtx = scope.typeCtx
	}
	if class, member, staticCall := strings.Cut(name, "::"); staticCall {
		if scope != nil {
			switch asciiLowerIdent(class) {
			case "self", "static":
				class = scope.className
			case "parent":
				class = relativeParentClass(scope.className, ctx)
			default:
				class = typeCtx.resolveClassLike(class)
			}
		} else {
			class = typeCtx.resolveClassLike(class)
		}
		if class != "" {
			if method, ok := resolveMethodView(ctx.Resolver, class, member); ok && method.IsStatic {
				checkResolvedCallArgTypes("Method "+class+"::"+method.Name, method, call.Args, scope, ctx, filename, issues, class)
			}
		}
		return
	}
	resolvedName := resolveFunctionNameForCall(name, typeCtx, ctx)
	function, ok := resolveFunctionView(ctx.Resolver, resolvedName)
	if !ok || len(function.Params) == 0 {
		return
	}
	checkResolvedCallArgTypes("Function "+function.Name, ResolvedMethod{
		Name:           function.Name,
		Params:         function.Params,
		TemplateParams: function.TemplateParams,
		TemplateBounds: function.TemplateBounds,
	}, call.Args, scope, ctx, filename, issues, "")
}

func checkNewArgTypes(node *ast.NewNode, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue) {
	if node == nil || len(node.Args) == 0 {
		return
	}
	className, method, ok := resolveConstructorForNew(node, scope, ctx)
	if !ok || len(method.Params) == 0 {
		return
	}
	checkResolvedCallArgTypes(fmt.Sprintf("Class %s constructor", className), method, node.Args, scope, ctx, filename, issues, className)
}

func methodCalleeClass(method ResolvedMethod, call *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext, filename string) string {
	if call != nil {
		if className, ok := inferTypeWithFacts(filename, call.Object, scope, ctx).SingleClassName(); ok {
			return className
		}
	}
	return method.DeclaringClass
}

func expectedCallParamType(param ResolvedParam, method ResolvedMethod, calleeClass string, ctx *AnalysisContext) Type {
	paramType := param.Type
	if ctx != nil && ctx.Resolver != nil && method.DeclaringClass != "" {
		paramType = expandResolvedClassTypeAliases(ctx.Resolver, method.DeclaringClass, paramType)
	}
	if bound, ok := resolvedMethodTemplateBound(paramType, method); ok {
		if strings.TrimSpace(bound) == "" {
			return MixedType()
		}
		return ParseType(bound)
	}
	if _, bound, ok := classTemplateParamBound(paramType, method.DeclaringClass, ctx); ok {
		if strings.TrimSpace(bound) == "" {
			return MixedType()
		}
		return ParseType(bound)
	}
	if name := openTemplateParamName(paramType, ctx); name != "" {
		return MixedType()
	}
	return bindCalleeSignatureType(expandUnboundClassTemplates(paramType, method.DeclaringClass, ctx), method.DeclaringClass, calleeClass, ctx)
}

func resolvedMethodTemplateBound(raw string, method ResolvedMethod) (string, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	if raw == "" || strings.ContainsAny(raw, `\\|&<>()`) {
		return "", false
	}
	for index, template := range method.TemplateParams {
		if raw != template {
			continue
		}
		if index < len(method.TemplateBounds) {
			return method.TemplateBounds[index], true
		}
		return "", true
	}
	return "", false
}

func classTemplateParamBound(raw, className string, ctx *AnalysisContext) (name, bound string, ok bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	if raw == "" || strings.ContainsAny(raw, `\\|&<>()`) || ctx == nil || ctx.Resolver == nil || className == "" {
		return "", "", false
	}
	class, found := resolveClassView(ctx.Resolver, className)
	if !found {
		return "", "", false
	}
	for index, template := range class.TemplateParams {
		if raw != template {
			continue
		}
		if index < len(class.TemplateBounds) {
			return template, class.TemplateBounds[index], true
		}
		return template, "", true
	}
	return "", "", false
}

func argumentTypeIssueMinimumLevel(expected, actual Type, scope *functionScope, ctx *AnalysisContext) int {
	if actual.hasBuiltin("false") && argumentExpectedTypeAcceptsActual(expected, actual.withoutBuiltin("false"), scope, ctx) {
		return 7
	}
	if actual.hasBuiltin("null") && argumentExpectedTypeAcceptsActual(expected, actual.withoutBuiltin("null"), scope, ctx) {
		return 8
	}
	if expected.hasBuiltin("non-empty-string") && actual.hasBuiltin("string") && len(actual.atoms) == 1 {
		return 7
	}
	if expected.hasBuiltin("non-empty-array") && actual.hasBuiltin("array") && len(actual.atoms) == 1 {
		return 7
	}
	if expected.hasAnyIntegerRefinement() && actual.hasBuiltin("int") && len(actual.atoms) == 1 {
		return 7
	}
	if isStringLiteralSet(expected) && isStringLiteralSet(actual) && actual.AcceptsWithContext(expected, scope, ctx) {
		return 7
	}
	if isBoundedIntegerInterval(expected) && isBoundedIntegerInterval(actual) && actual.AcceptsWithContext(expected, scope, ctx) {
		return 7
	}
	if actual.AcceptsWithContext(expected, scope, ctx) {
		return 8
	}
	return 5
}

func isStringLiteralSet(typ Type) bool {
	if len(typ.atoms) == 0 {
		return false
	}
	for _, atom := range typ.sortedAtoms() {
		if _, ok := stringLiteralAtomValue(atom); !ok {
			return false
		}
	}
	return true
}

func isBoundedIntegerInterval(typ Type) bool {
	if len(typ.atoms) != 1 {
		return false
	}
	interval, ok := integerAtomInterval(typ.sortedAtoms()[0])
	return ok && !interval.lowerUnbounded && !interval.upperUnbounded
}

func argumentExpectedTypeAcceptsActual(expected, actual Type, scope *functionScope, ctx *AnalysisContext) bool {
	actual = applyScopeTemplateBounds(actual, scope)
	if actual.hasBuiltin("string") && len(actual.atoms) == 1 {
		for _, atom := range expected.atoms {
			if strings.HasPrefix(atom.key, "string-literal:") {
				// PHPStan 2.2.5 level 5 accepts a broad string at an exact
				// literal parameter boundary even though the types differ.
				return true
			}
		}
	}
	return expected.AcceptsWithContext(actual, scope, ctx)
}

func isCallableArrayExpr(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) bool {
	arr, ok := expr.(*ast.ArrayNode)
	if !ok || len(arr.Elements) != 2 {
		return false
	}
	var values [2]ast.Node
	for i, elem := range arr.Elements {
		if item, ok := elem.(*ast.ArrayItemNode); ok {
			if item.Key != nil {
				return false
			}
			values[i] = item.Value
		} else {
			values[i] = elem
		}
		if values[i] == nil {
			return false
		}
	}
	// Element 1 must be a method name (string or unknown/mixed).
	methodType := inferArgumentTypeWithFacts(filename, values[1], scope, ctx)
	if !methodType.IsEmpty() && !methodType.hasBuiltin("mixed") && !ParseType("string").AcceptsWithContext(methodType, scope, ctx) {
		return false
	}
	// Element 0 must be an object, class-string/string, or unknown/mixed.
	targetType := inferArgumentTypeWithFacts(filename, values[0], scope, ctx)
	if targetType.IsEmpty() || targetType.hasBuiltin("mixed") {
		return true
	}
	return ParseType("object|string").AcceptsWithContext(targetType, scope, ctx)
}

func genericArgumentTypeAccepts(expectedRaw string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) (bool, bool) {
	expected, ok := parseExactGenericTypeFromString(strings.TrimSpace(expectedRaw))
	if !ok {
		return false, false
	}
	actual, ok := genericContextForArgument(expr, scope)
	if !ok {
		return false, false
	}

	ft := fileTypeContextForScope(scope)
	if isBuiltinArrayGeneric(expected.ClassName) && isBuiltinArrayGeneric(actual.ClassName) {
		expectedKey, expectedValue, expectedOK := iterableTypesFromGeneric(expected)
		actualKey, actualValue, actualOK := iterableTypesFromGeneric(actual)
		if !expectedOK || !actualOK {
			return false, false
		}
		var expectedValueText string
		switch len(expected.TypeArguments) {
		case 1:
			expectedValueText = expected.TypeArguments[0]
		case 2:
			if !phpDocTypeIsSubtype(actualKey.String(), expectedKey.String(), ft, ctx) {
				return false, true
			}
			expectedValueText = expectedValue.String()
		default:
			return false, false
		}
		if phpDocTypeIsSubtype(actualValue.String(), expectedValueText, ft, ctx) {
			return true, true
		}
		_, expectedRawValue, _ := rawIterableTemplateTypes(expected)
		return nullableArrayValueAcceptsList(expectedRawValue, actual, ft, ctx), true
	}

	actualRaw := genericInstanceTypeString(actual)
	if !samePHPDocClass(expected.ClassName, actual.ClassName, ft, ctx) {
		inherited, found := inheritedPHPDocGeneric(actual, expected.ClassName, ft, ctx, 0, make(map[string]struct{}))
		if !found {
			return false, false
		}
		actualRaw = genericInstanceTypeString(inherited)
	}
	expectedRaw = genericInstanceTypeString(expected)
	return phpDocTypeIsSubtype(actualRaw, expectedRaw, ft, ctx), true
}

// The native view of a PHPDoc list parameter may normalize its inner list to
// array. A known list still fits that nullable array arm, but the Type
// projection loses the raw nested shape needed to compare keys and values.
// Keep this fallback restricted to one nullable array arm and one known list
// arm; other unions and generic container relationships use the existing path.
func nullableArrayValueAcceptsList(expectedRaw string, actual GenericInstance, ft FileTypeContext, ctx *AnalysisContext) bool {
	expectedRaw = stripBalancedOuterTypeParens(strings.TrimSpace(expectedRaw))
	if !strings.HasPrefix(expectedRaw, "?") && len(splitTopLevelTypes(expectedRaw, '|')) != 2 {
		return false
	}
	expected, ok := parseNullableCallSiteGeneric(expectedRaw)
	if !ok || !strings.EqualFold(expected.ClassName, "array") {
		return false
	}
	_, actualRaw, ok := rawIterableTemplateTypes(actual)
	if !ok {
		return false
	}
	list, ok := parseNullableCallSiteGeneric(stripBalancedOuterTypeParens(strings.TrimSpace(actualRaw)))
	if !ok || len(list.TypeArguments) != 1 ||
		(!strings.EqualFold(list.ClassName, "list") && !strings.EqualFold(list.ClassName, "non-empty-list")) {
		return false
	}
	switch len(expected.TypeArguments) {
	case 1:
		return phpDocTypeIsSubtype(list.TypeArguments[0], expected.TypeArguments[0], ft, ctx)
	case 2:
		return phpDocTypeIsSubtype("int", expected.TypeArguments[0], ft, ctx) &&
			phpDocTypeIsSubtype(list.TypeArguments[0], expected.TypeArguments[1], ft, ctx)
	default:
		return false
	}
}

func genericInstanceTypeString(instance GenericInstance) string {
	return instance.ClassName + "<" + strings.Join(instance.TypeArguments, ", ") + ">"
}

// Bind literal spreads in PHP argument order. String keys are named
// arguments. Leave spreads with uncertain keys or values in their original
// form so the checker stops where ordering becomes unknown.
func expandLiteralArgumentSpreads(args []ast.Node) []ast.Node {
	var expanded []ast.Node
	seenNamed := false
	for i, arg := range args {
		spread, unpacked := arg.(*ast.UnpackedArgumentNode)
		if !unpacked {
			if expanded != nil {
				_, named := arg.(*ast.NamedArgumentNode)
				if seenNamed && !named {
					return args
				}
				seenNamed = seenNamed || named
				expanded = append(expanded, arg)
			}
			continue
		}
		if expanded == nil {
			for _, earlier := range args[:i] {
				if _, named := earlier.(*ast.NamedArgumentNode); named {
					return args
				}
			}
		}
		list, ok := spread.Expr.(*ast.ArrayNode)
		if !ok || seenNamed {
			return args
		}
		if expanded == nil {
			expanded = make([]ast.Node, i, len(args)-1+len(list.Elements))
			copy(expanded, args[:i])
		}
		var keys map[string]struct{}
		var integerKeys map[int64]struct{}
		var nextIntegerKey int64
		for _, element := range list.Elements {
			item, ok := element.(*ast.ArrayItemNode)
			if !ok || item.Unpack || item.ByRef || item.Value == nil {
				return args
			}
			if item.Key == nil {
				if seenNamed {
					return args
				}
				if nextIntegerKey == math.MaxInt64 {
					return args
				}
				if integerKeys != nil {
					integerKeys[nextIntegerKey] = struct{}{}
				}
				nextIntegerKey++
				expanded = append(expanded, item.Value)
				continue
			}
			name, ok := literalArrayKey(item.Key)
			if !ok || name == "" {
				return args
			}
			if key, err := strconv.ParseInt(name, 10, 64); err == nil && strconv.FormatInt(key, 10) == name {
				if seenNamed || key < 0 || key == math.MaxInt64 {
					return args
				}
				if integerKeys == nil {
					// Before the first explicit integer key, the
					// positional elements had consecutive keys.
					integerKeys = make(map[int64]struct{}, len(list.Elements))
					for previous := int64(0); previous < nextIntegerKey; previous++ {
						integerKeys[previous] = struct{}{}
					}
				}
				if _, duplicate := integerKeys[key]; duplicate {
					return args
				}
				integerKeys[key] = struct{}{}
				nextIntegerKey = max(nextIntegerKey, key+1)
				expanded = append(expanded, item.Value)
				continue
			}
			if _, duplicate := keys[name]; duplicate {
				// Duplicate array keys replace earlier values.
				return args
			}
			if keys == nil {
				keys = make(map[string]struct{})
			}
			keys[name] = struct{}{}
			seenNamed = true
			expanded = append(expanded, &ast.NamedArgumentNode{
				Name: name, Value: item.Value, Pos: item.Pos, EndPos: item.EndPos,
			})
		}
	}
	if expanded != nil {
		return expanded
	}
	return args
}

func checkResolvedCallArgTypes(target string, method ResolvedMethod, args []ast.Node, scope *functionScope, ctx *AnalysisContext, filename string, issues *[]AnalysisIssue, calleeClass string) {
	if len(method.Params) == 0 || len(args) == 0 {
		return
	}
	args = expandLiteralArgumentSpreads(args)
	if len(args) == 0 {
		return
	}
	if len(method.TemplateParams) > 0 {
		bindings := bindCallSiteFunctionTemplates(ResolvedFunction{
			Params:         method.Params,
			TemplateParams: method.TemplateParams,
			TemplateBounds: method.TemplateBounds,
		}, args, scope, ctx)
		for index, name := range method.TemplateParams {
			if index < len(method.TemplateBounds) && strings.TrimSpace(method.TemplateBounds[index]) != "" {
				bindings[name] = method.TemplateBounds[index]
			}
		}
		method.Params = append([]ResolvedParam(nil), method.Params...)
		for index := range method.Params {
			param := &method.Params[index]
			param.Type = ApplyTemplateBindings(param.Type, bindings)
			param.CallableReturnType = ApplyTemplateBindings(param.CallableReturnType, bindings)
			// Method callback templates keep their existing conservative signature gate.
			if method.DeclaringClass == "" {
				param.CallableSignature = ApplyTemplateBindings(param.CallableSignature, bindings)
			}
		}
	}

	// Only named arguments can bind a slot ahead of the positional cursor.
	// Delay the name index and used slots until a named argument occurs.
	var nameToIndex map[string]int
	var namedSlots map[int]struct{}
	variadicIndex := -1
	for idx := len(method.Params) - 1; idx >= 0; idx-- {
		if method.Params[idx].IsVariadic {
			variadicIndex = idx
			break
		}
	}

	nextPositionalParam := 0

	for _, argNode := range args {
		if _, ok := argNode.(*ast.UnpackedArgumentNode); ok {
			// Cannot infer concrete type count/order for unpacked arguments.
			return
		}

		argExpr := argumentValue(argNode)
		if argExpr == nil {
			continue
		}

		paramIndex := -1

		if namedArg, ok := argNode.(*ast.NamedArgumentNode); ok {
			// A short signature or single lookup is cheaper to scan.
			if len(args) == 1 || len(method.Params) <= 16 {
				for idx := range method.Params {
					if method.Params[idx].Name == namedArg.Name {
						paramIndex = idx
						break
					}
				}
			} else {
				if nameToIndex == nil {
					nameToIndex = make(map[string]int, len(method.Params))
					for index, param := range method.Params {
						nameToIndex[param.Name] = index
					}
				}
				if idx, found := nameToIndex[namedArg.Name]; found {
					paramIndex = idx
				}
			}
			if paramIndex < 0 {
				paramIndex = variadicIndex
			}
			if paramIndex < 0 {
				continue
			}
			// A single argument cannot be followed by a positional one.
			if len(args) > 1 {
				if namedSlots == nil {
					namedSlots = make(map[int]struct{})
				}
				namedSlots[paramIndex] = struct{}{}
			}
		} else {
			for nextPositionalParam < len(method.Params) {
				if _, alreadyUsed := namedSlots[nextPositionalParam]; alreadyUsed {
					nextPositionalParam++
					continue
				}
				break
			}

			if nextPositionalParam < len(method.Params) {
				paramIndex = nextPositionalParam
				nextPositionalParam++
			} else if variadicIndex >= 0 {
				paramIndex = variadicIndex
			} else {
				return
			}
		}

		if paramIndex < 0 || paramIndex >= len(method.Params) {
			continue
		}

		param := method.Params[paramIndex]
		expected := expectedCallParamType(param, method, calleeClass, ctx)
		if target == "Callable" && scope != nil {
			if bound, declared := scope.templateBounds[asciiLowerIdent(param.Type)]; declared {
				expected = ParseType(bound)
				if expected.IsEmpty() {
					expected = MixedType()
				}
			}
		}
		if expected.IsEmpty() {
			continue
		}

		actual := inferArgumentTypeWithFacts(filename, argExpr, scope, ctx)
		signatureMismatch := false
		callableActual := ""
		if param.CallableSignature != "" && !callableContractUsesOpenTemplates(param.CallableSignature, method, scope, ctx) {
			if wanted, ok := parseCallableContract(param.CallableSignature, FileTypeContext{}, nil); ok {
				for i := range wanted.params {
					wanted.params[i].Type = bindCalleeSignatureType(wanted.params[i].Type, method.DeclaringClass, calleeClass, ctx).dnfString()
				}
				wanted.returnType = bindCalleeSignatureType(wanted.returnType.dnfString(), method.DeclaringClass, calleeClass, ctx)
				if supplied, known := inferCallableExpressionSignature(argExpr, scope, ctx); known {
					signatureMismatch = callableContractMismatch(wanted, supplied, scope, ctx)
					callableActual = callableContractDisplay(supplied, "Closure")
				}
			}
		}
		genericCompatible, hasGenericContract := genericArgumentTypeAccepts(param.Type, argExpr, scope, ctx)
		if !signatureMismatch && (!hasGenericContract || genericCompatible) &&
			(argumentExpectedTypeAcceptsActual(expected, actual, scope, ctx) ||
				(expected.hasBuiltin("callable") && isCallableArrayExpr(filename, argExpr, scope, ctx))) {
			continue
		}
		minimumLevel := argumentTypeIssueMinimumLevel(expected, actual, scope, ctx)
		if genericCompatible == false && hasGenericContract {
			minimumLevel = 5
		} else if signatureMismatch {
			minimumLevel = 5
		}
		if !analysisLevelAtLeast(ctx, minimumLevel) {
			continue
		}

		actualLabel := actual.String()
		expectedLabel := expected.String()
		if signatureMismatch {
			expectedLabel = param.CallableSignature
			actualLabel = callableActual
		}
		if actualLabel == "" {
			actualLabel = "mixed"
		}
		if hasGenericContract && !genericCompatible {
			expectedLabel = param.Type
			if generic, ok := genericContextForArgument(argExpr, scope); ok {
				actualLabel = genericInstanceTypeString(generic)
			}
		}

		argLabel := strconv.Itoa(paramIndex + 1)
		if named, ok := argNode.(*ast.NamedArgumentNode); ok {
			argLabel = "$" + named.Name
		}
		pos := argExpr.GetPos()
		*issues = append(*issues, AnalysisIssue{
			Filename: filename,
			Line:     pos.Line,
			Column:   pos.Column,
			Code:     "A.ARG.TYPE",
			Message:  fmt.Sprintf("%s argument %s expects %s, got %s", target, argLabel, expectedLabel, actualLabel),
		})
	}
}

func inferArgumentTypeWithFacts(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	actual := inferTypeWithFacts(filename, expr, scope, ctx)
	if enumValue := inferBackedEnumCaseValueType(expr, scope, ctx); !enumValue.IsEmpty() {
		return enumValue
	}
	// Generated expression facts are collected before this call-site walk and
	// can miss branch-local narrowing or assignment joins. The live function
	// scope is authoritative for a local variable at the point of the call.
	if variable, ok := expr.(*ast.VariableNode); ok && scope != nil {
		if contextual, found := scope.variable(variable.Name); found && !contextual.IsEmpty() {
			actual = contextual
			if scope.functionScopeContext != nil {
				var bindings map[string]string
				for _, atom := range actual.atoms {
					if atom.kind != typeKindClass {
						continue
					}
					if bound, declared := scope.templateBounds[asciiLowerIdent(atom.display)]; declared {
						if bindings == nil {
							bindings = make(map[string]string)
						}
						if bound == "" {
							bound = "mixed"
						}
						bindings[atom.display] = "(" + bound + ")"
					}
				}
				if len(bindings) > 0 {
					actual = ParseType(ApplyTemplateBindings(actual.dnfString(), bindings))
				}
			}
		}
	}
	switch node := expr.(type) {
	case *ast.StringLiteral:
		if isPlainStringType(actual) {
			return stringLiteralType(node.Value)
		}
	case *ast.StringNode:
		if isPlainStringType(actual) {
			return stringLiteralType(node.Value)
		}
	}
	if refined := refineLiteralEmptiness(expr, actual); !refined.IsEmpty() {
		return refined
	}
	switch node := expr.(type) {
	case *ast.ArrayAccessNode:
		field := lookupArrayShapeField(arrayShapeFieldsOf(node.Var, scope, ctx), node.Index, scope)
		if field.stringRefinement != "" && isPlainStringType(actual) {
			return ParseType(field.stringRefinement)
		}
	case *ast.IntegerLiteral:
		return ParseType(strconv.FormatInt(node.Value, 10))
	case *ast.IntegerNode:
		return ParseType(strconv.FormatInt(node.Value, 10))
	}
	return actual
}

func refineLiteralEmptiness(expr ast.Node, inferred Type) Type {
	switch node := expr.(type) {
	case *ast.StringLiteral:
		if isPlainStringType(inferred) {
			return inferredStringLiteralArgumentType(node.Value)
		}
	case *ast.StringNode:
		if isPlainStringType(inferred) {
			return inferredStringLiteralArgumentType(node.Value)
		}
	case *ast.ArrayNode:
		if inferred.hasBuiltin("array") && len(inferred.atoms) == 1 {
			if typ, known := inferredArrayLiteralEmptiness(node); known {
				return typ
			}
		}
	}
	return EmptyType()
}

func refineLiteralAssignmentType(expr ast.Node, inferred Type) Type {
	if isPlainStringType(inferred) {
		switch node := expr.(type) {
		case *ast.StringLiteral:
			return stringLiteralType(node.Value)
		case *ast.StringNode:
			return stringLiteralType(node.Value)
		}
	}
	if refined := refineLiteralEmptiness(expr, inferred); !refined.IsEmpty() {
		return refined
	}
	if inferred.hasBuiltin("int") && len(inferred.atoms) == 1 {
		switch node := expr.(type) {
		case *ast.IntegerLiteral:
			return ParseType(strconv.FormatInt(node.Value, 10))
		case *ast.IntegerNode:
			return ParseType(strconv.FormatInt(node.Value, 10))
		}
	}
	return EmptyType()
}

func inferredArrayLiteralEmptiness(node *ast.ArrayNode) (Type, bool) {
	if node == nil {
		return Type{}, false
	}
	if len(node.Elements) == 0 {
		return ParseType("empty-array"), true
	}
	for _, element := range node.Elements {
		item, ok := element.(*ast.ArrayItemNode)
		if !ok || item == nil {
			return Type{}, false
		}
		if !item.Unpack {
			return ParseType("non-empty-array"), true
		}
	}
	return Type{}, false
}

func isPlainStringType(typ Type) bool {
	return typ.hasBuiltin("string") && len(typ.atoms) == 1
}

func inferredStringLiteralArgumentType(value string) Type {
	return ParseType(quotePHPDocStringLiteral(value))
}

func stringLiteralType(value string) Type {
	key := "string-literal:" + value
	atom := typeAtom{key: key, display: strconv.Quote(value), kind: typeKindBuiltin}
	return Type{atoms: map[string]typeAtom{key: atom}, alternatives: [][]string{{key}}}
}

func resolveMethodForCall(call *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext, filename string) (ResolvedMethod, bool) {
	if call == nil {
		return ResolvedMethod{}, false
	}
	if object, ok := call.Object.(*ast.VariableNode); ok && object.Name == "this" {
		if method, ok := resolveSameClassMethod(scope, call.Method); ok {
			return method, true
		}
	}

	objectType := inferTypeWithFacts(filename, call.Object, scope, ctx)
	className, typeArgs, ok := genericReceiver(objectType)
	if !ok {
		return ResolvedMethod{}, false
	}
	if scope != nil && scope.className != "" && strings.EqualFold(className, scope.className) {
		if method, ok := resolveSameClassMethod(scope, call.Method); ok {
			return method, true
		}
	}

	if scope != nil && scope.genericContext != nil {
		if varNode, ok := call.Object.(*ast.VariableNode); ok {
			if genInst, hasGeneric := scope.genericContext[varNode.Name]; hasGeneric {
				if ctx != nil && ctx.Resolver != nil {
					if method, ok := resolveMethodWithGenerics(ctx.Resolver, genInst.ClassName, call.Method, genInst.TypeArguments); ok {
						return method, true
					}
				}
			}
		}
	}

	if ctx != nil && ctx.Resolver != nil {
		if method, ok := resolveMethodWithGenerics(ctx.Resolver, className, call.Method, typeArgs); ok {
			return method, true
		}
	}
	if scope != nil {
		if classData, ok := analysisClassScopeDataByName(ctx, className, scope.typeCtx); ok {
			if method, ok := classData.methods[asciiLowerIdent(call.Method)]; ok {
				return method, true
			}
		}
	}
	return ResolvedMethod{}, false
}

func argumentValue(node ast.Node) ast.Node {
	switch n := node.(type) {
	case *ast.NamedArgumentNode:
		return n.Value
	case *ast.UnpackedArgumentNode:
		return n.Expr
	default:
		return node
	}
}

func init() {
	RegisterAnalysisRuleWithLevel("A.ARG.TYPE", 5, "level5", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
		rule := &ArgumentTypeRule{}
		return rule.CheckIssues(nodes, filename, ctx)
	})
}
