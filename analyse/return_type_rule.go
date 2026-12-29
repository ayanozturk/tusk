package analyse

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/ast"
)

type ReturnTypeRule struct{}

const returnNeverCode = "A.RETURN.NEVER"

const (
	returnVoidCode = "A.RETURN.VOID"
	voidPureCode   = "A.VOID.PURE"
)

type observedReturn struct {
	Type Type
	Pos  ast.Position
	Expr ast.Node
}

type expressionTypeInferer func(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type

// scopeTypeLayer is a persistent type map used by branch-sensitive scopes.
// A clone shares its immutable layer chain; the first write adds a small
// writable delta instead of copying every type visible at that branch.
type scopeTypeLayer struct {
	values map[string]Type
	parent *scopeTypeLayer
	depth  int
	name   string
	typ    Type
	hasOne bool
}

const maxScopeTypeLayerDepth = 16

func rootScopeTypeLayer(values map[string]Type) *scopeTypeLayer {
	return &scopeTypeLayer{values: values, depth: 1}
}

func deltaScopeTypeLayer(parent *scopeTypeLayer) *scopeTypeLayer {
	if parent == nil {
		return rootScopeTypeLayer(nil)
	}
	if parent.depth < maxScopeTypeLayerDepth {
		return &scopeTypeLayer{parent: parent, depth: parent.depth + 1}
	}

	capacity := 0
	for current := parent; current != nil; current = current.parent {
		capacity += len(current.values)
		if current.hasOne {
			capacity++
		}
	}
	values := make(map[string]Type, capacity)
	layers := make([]*scopeTypeLayer, 0, parent.depth)
	for current := parent; current != nil; current = current.parent {
		layers = append(layers, current)
	}
	for i := len(layers) - 1; i >= 0; i-- {
		for name, typ := range layers[i].values {
			values[name] = typ
		}
		if layers[i].hasOne {
			values[layers[i].name] = layers[i].typ
		}
	}
	return rootScopeTypeLayer(values)
}

func (l *scopeTypeLayer) get(name string) (Type, bool) {
	for current := l; current != nil; current = current.parent {
		if current.hasOne && current.name == name {
			return current.typ, true
		}
		if typ, ok := current.values[name]; ok {
			return typ, true
		}
	}
	return EmptyType(), false
}

func (l *scopeTypeLayer) set(name string, typ Type) {
	if l.hasOne && l.name == name {
		l.typ = typ
		return
	}
	if !l.hasOne && len(l.values) == 0 {
		l.name = name
		l.typ = typ
		l.hasOne = true
		return
	}
	if l.values == nil {
		l.values = make(map[string]Type)
	}
	l.values[name] = typ
}

type functionScope struct {
	*functionScopeContext
	variables              *scopeTypeLayer
	properties             *scopeTypeLayer
	callableInferenceDepth uint8
	variablesOwned         bool
	propertiesOwned        bool
	callableSignatures     map[string]callableSignature
	callablesShared        bool
	arrayShapeCallables    map[string]map[string]arrayShapeField
	arrayShapesShared      bool
	arrayIndexKeys         map[string][]string
	arrayIndexKeysShared   bool
	// genericContext maps variable names to their generic class instantiations
	// e.g., "$coll" → (className: "Collection", typeArguments: ["User"])
	genericContext       map[string]GenericInstance
	genericContextShared bool
}

type callableSignature struct {
	returnType Type
	params     []ResolvedParam
}

// functionScopeContext is immutable after scope construction. Branch clones
// share it instead of copying the class and file-context map headers into every
// short-lived functionScope value.
type functionScopeContext struct {
	templateBounds          map[string]string
	className               string
	typeCtx                 FileTypeContext
	typeAliases             map[string]string
	propertyDecls           map[string]Type
	methods                 map[string]ResolvedMethod
	methodReturns           map[string]Type
	propertyCallableReturns map[string]Type
	classConstantValues     map[string]string
	propertyArrayShapes     map[string]map[string]arrayShapeField
	methodArrayShapes       map[string]map[string]arrayShapeField
	providedMethods         map[string]map[string]struct{}
	truthyGuards            map[string]ast.Node
	exceptionSources        map[string]*ast.NewNode
}

type classScopeData struct {
	className               string
	propertyDecls           map[string]Type
	properties              map[string]Type
	methods                 map[string]ResolvedMethod
	methodReturns           map[string]Type
	propertyCallableReturns map[string]Type
	propertyArrayShapes     map[string]map[string]arrayShapeField
	methodArrayShapes       map[string]map[string]arrayShapeField
}

type ReturnTypeError struct {
	FuncName     string
	DeclaredType string
	ActualType   string
	Pos          ast.Position
}

func (e *ReturnTypeError) Error() string {
	return fmt.Sprintf("Function %s: return type mismatch, declared: %s, actual: %s at %d:%d", e.FuncName, e.DeclaredType, e.ActualType, e.Pos.Line, e.Pos.Column)
}

func (r *ReturnTypeRule) CheckFunctionReturnType(fn *ast.FunctionNode, class *ast.ClassNode, typeCtx FileTypeContext, ctx *AnalysisContext) []error {
	return r.checkFunctionReturnType("", fn, class, typeCtx, ctx)
}

func (r *ReturnTypeRule) checkFunctionReturnType(filename string, fn *ast.FunctionNode, class *ast.ClassNode, typeCtx FileTypeContext, ctx *AnalysisContext) []error {
	declaredType := declaredFunctionReturnTypeInClassWithContext(fn, class, typeCtx, ctx)
	if declaredType.IsEmpty() {
		return nil // no declared return type, nothing to check
	}
	if declaredType.String() == "never" {
		return nil // explicit returns from never functions use returnNeverCode
	}
	if declaredType.String() == "void" {
		return nil // value returns from void functions use returnVoidCode
	}

	// Collect all actual return types
	returnTypes := map[string]int{}
	var firstMismatch *ReturnTypeError
	scope := analysisFunctionScope(ctx, class, fn, typeCtx)
	observedReturns := collectObservedReturns(filename, fn.Body, scope, ctx)
	if returnsSameDocumentedParameter(fn, class, typeCtx, declaredType, observedReturns) {
		return nil
	}
	for _, ret := range observedReturns {
		actualType := ret.Type
		if enumCaseReturnMatches(declaredType, ret.Expr, scope, ctx) {
			actualType = declaredType
		}
		// Preserve symbolic template identity where the declaration accepts it;
		// otherwise its bound can establish compatibility with a native return.
		compatible := declaredType.AcceptsWithContext(actualType, scope, ctx)
		if !compatible {
			if template, single := actualType.SingleClassName(); single {
				if bound := scope.templateBounds[asciiLowerIdent(template)]; bound != "" {
					actualType = ParseType(bound)
					compatible = declaredType.AcceptsWithContext(actualType, scope, ctx)
				}
			}
		}
		actualLabel := actualType.String()
		if actualLabel == "" {
			actualLabel = "mixed"
		}
		returnTypes[actualLabel]++
		if firstMismatch == nil && !compatible {
			firstMismatch = &ReturnTypeError{
				FuncName:     fn.Name,
				DeclaredType: declaredType.String(),
				ActualType:   actualLabel,
				Pos:          ret.Pos,
			}
		}
	}
	declaredLabel := declaredType.String()
	if len(returnTypes) > 0 && returnTypes[declaredLabel] == 0 {
		// If none of the observed actual types are exactly the declared type,
		// check if any observed type is still compatible (e.g., mixed, float vs int, void vs null).
		hasCompatible := false
		var foundTypes []string
		for t := range returnTypes {
			foundTypes = append(foundTypes, t)
			if declaredType.AcceptsWithContext(ParseType(t), scope, ctx) {
				hasCompatible = true
			}
		}
		sort.Strings(foundTypes)
		if !hasCompatible {
			pos := fn.GetPos()
			if len(observedReturns) == 1 && firstMismatch != nil && firstMismatch.Pos.Line > pos.Line {
				pos = firstMismatch.Pos
			}
			return []error{&ReturnTypeError{
				FuncName:     fn.Name,
				DeclaredType: declaredLabel,
				ActualType:   fmt.Sprintf("%v", foundTypes),
				Pos:          pos,
			}}
		}
	}
	if len(returnTypes) > 1 {
		// If all observed types are compatible with the declared type, do not report.
		allCompat := true
		var foundTypes []string
		for t := range returnTypes {
			foundTypes = append(foundTypes, t)
			if !declaredType.AcceptsWithContext(ParseType(t), scope, ctx) {
				allCompat = false
			}
		}
		sort.Strings(foundTypes)
		if !allCompat {
			return []error{&ReturnTypeError{
				FuncName:     fn.Name,
				DeclaredType: declaredLabel,
				ActualType:   fmt.Sprintf("multiple: %v", foundTypes),
				Pos:          fn.GetPos(),
			}}
		}
	}
	if firstMismatch != nil {
		return []error{firstMismatch}
	}
	return nil
}

func enumCaseReturnMatches(declared Type, expr ast.Node, scope *functionScope, ctx *AnalysisContext) bool {
	fetch, ok := expr.(*ast.ClassConstFetchNode)
	if !ok || fetch == nil || fetch.Const == "" || fetch.Const == "class" || scope == nil || ctx == nil || ctx.Resolver == nil {
		return false
	}
	declaredName, ok := declared.SingleClassName()
	if !ok {
		return false
	}
	separator := strings.LastIndex(declaredName, "::")
	if separator <= 0 || separator+2 == len(declaredName) {
		return false
	}
	expectedEnum := strings.TrimPrefix(declaredName[:separator], `\`)
	expectedCase := declaredName[separator+2:]
	className := scope.typeCtx.resolveClassLike(fetch.Class)
	switch asciiLowerIdent(strings.TrimPrefix(fetch.Class, `\`)) {
	case "self", "static":
		className = scope.className
	}
	className = strings.TrimPrefix(className, `\`)
	if !strings.EqualFold(className, expectedEnum) || !strings.EqualFold(fetch.Const, expectedCase) {
		return false
	}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok || class.Kind != "enum" {
		return false
	}
	_, ok = ctx.Resolver.ResolveConstant(className, fetch.Const)
	return ok
}

func returnsSameDocumentedParameter(fn *ast.FunctionNode, class *ast.ClassNode, typeCtx FileTypeContext, declaredType Type, returns []observedReturn) bool {
	if fn == nil || fn.PHPDoc == nil || strings.TrimSpace(fn.PHPDoc.ReturnType) == "" || len(returns) == 0 {
		return false
	}
	var classPHPDoc *ast.PHPDocNode
	if class != nil {
		classPHPDoc = class.PHPDoc
	}
	aliases := phpDocTypeAliasBindings(classPHPDoc, fn.PHPDoc)
	returnType := expandPHPDocTypeAliases(fn.PHPDoc.ReturnType, aliases)
	if indexed, ok := resolvePHPDocIndexedTypes(returnType, typeCtx); ok {
		returnType = indexed
	}
	returnType = normalizeTemplateAwareType(returnType, typeCtx, phpDocTemplateNames(class, fn.PHPDoc))
	if returnType == "" || !declaredType.Accepts(ParseType(returnType)) {
		return false
	}
	parameterTypes := make(map[string]string, len(fn.Params))
	for _, node := range fn.Params {
		param, ok := node.(*ast.ParamNode)
		if !ok || fn.PHPDoc.GetParamTypeFromPHPDoc(param.Name) == "" {
			continue
		}
		raw := expandPHPDocTypeAliases(fn.PHPDoc.GetParamTypeFromPHPDoc(param.Name), aliases)
		if indexed, ok := resolvePHPDocIndexedTypes(raw, typeCtx); ok {
			raw = indexed
		}
		parameterTypes[param.Name] = normalizeTemplateAwareType(raw, typeCtx, phpDocTemplateNames(class, fn.PHPDoc))
	}
	for _, ret := range returns {
		variable, ok := ret.Expr.(*ast.VariableNode)
		if !ok || !sameResolvedType(returnType, parameterTypes[variable.Name]) {
			return false
		}
	}
	return true
}

func (r *ReturnTypeRule) CheckIssues(nodes []ast.Node, filename string, ctx *AnalysisContext) []AnalysisIssue {
	return returnTypeIssuesForFile(filename, nodes, ctx)
}

func returnTypeIssuesForFile(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	ctx = ensureStructuralIssues(filename, nodes, ctx)
	if !ctx.hasReturnTypeIssues {
		collectReturnTypeIssues(filename, ctx)
	}
	return ctx.returnTypeIssues
}

func collectReturnTypeIssues(filename string, ctx *AnalysisContext) {
	if ctx.hasReturnTypeIssues {
		return
	}
	ctx.returnTypeIssues = CheckReturnTypeIssuesFromCST(filename, ctx.Content, ctx)
	ctx.hasReturnTypeIssues = true
}

func appendReturnTypeOnNode(filename string, node ast.Node, class *ast.ClassNode, fileCtx FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	fn, ok := node.(*ast.FunctionNode)
	if !ok {
		return
	}
	declared := declaredFunctionReturnTypeInClass(fn, class, fileCtx)
	if class == nil && fn.Name != "" && declared.String() == "void" && triviallyPureVoidFunction(fn) {
		*issues = append(*issues, issueSpan(filename, fn, voidPureCode, fmt.Sprintf("Function %s returns void without side effects", fn.Name)))
	}
	if !analysisLevelAtLeast(ctx, 3) {
		return
	}
	if declared.String() == "void" {
		scope := analysisFunctionScope(ctx, class, fn, fileCtx)
		for _, ret := range collectObservedReturns(filename, fn.Body, scope, ctx) {
			if ret.Expr == nil {
				continue
			}
			name := fn.Name
			if name == "" {
				name = "closure"
			}
			*issues = append(*issues, issue(filename, ret.Pos, returnVoidCode, fmt.Sprintf("Function %s with return type void should not return a value", name)))
		}
	}
	if declared.String() == "never" {
		scope := analysisFunctionScope(ctx, class, fn, fileCtx)
		for _, ret := range collectObservedReturns(filename, fn.Body, scope, ctx) {
			name := fn.Name
			if name == "" {
				name = "closure"
			}
			*issues = append(*issues, issue(filename, ret.Pos, returnNeverCode, fmt.Sprintf("Function %s should never return", name)))
		}
		if !hasModifier(fn.Modifiers, "abstract") && !functionContainsYield(fn) && functionMayFallThrough(fn, filename, ctx, scope) {
			name := fn.Name
			if name == "" {
				name = "closure"
			}
			*issues = append(*issues, issueSpan(filename, fn, returnNeverCode, fmt.Sprintf("Function %s should always terminate", name)))
		}
	}
	rule := ReturnTypeRule{}
	for _, err := range rule.checkFunctionReturnType(filename, fn, class, fileCtx, ctx) {
		pos := fn.GetPos()
		if typedErr, ok := err.(*ReturnTypeError); ok {
			pos = typedErr.Pos
		}
		*issues = append(*issues, AnalysisIssue{
			Filename: filename,
			Line:     pos.Line,
			Column:   pos.Column,
			Code:     "A.RETURN.TYPE",
			Message:  err.Error(),
		})
	}
	if missingReturnValue(fn, class, filename, fileCtx, ctx) {
		name := fn.Name
		if name == "" {
			name = "closure"
		}
		declared := declaredFunctionReturnTypeInClass(fn, class, fileCtx).String()
		message := fmt.Sprintf("Function %s: declared return type %s but not all paths return a value", name, declared)
		if pos, ok := singleConditionalExitPosition(fn); ok {
			*issues = append(*issues, issue(filename, pos, "A.RETURN.TYPE", message))
		} else {
			*issues = append(*issues, issueSpan(filename, fn, "A.RETURN.TYPE", message))
		}
	}
}

// singleConditionalExitPosition locates the false path of a final if whose
// sole true-path statement returns a value. This locates an already-detected
// missing return without reinterpreting other control-flow shapes.
func singleConditionalExitPosition(fn *ast.FunctionNode) (ast.Position, bool) {
	if fn.ReturnType != nil && len(fn.Body) != 0 {
		if tail, ok := fn.Body[len(fn.Body)-1].(*ast.IfNode); ok && tail != nil &&
			len(tail.Body) == 1 && len(tail.ElseIfs) == 0 && tail.Else == nil && tail.Pos.Line > fn.Pos.Line {
			if ret, ok := tail.Body[0].(*ast.ReturnNode); ok && ret != nil && ret.Expr != nil {
				return tail.Pos, true
			}
		}
	}
	return ast.Position{}, false
}

func triviallyPureVoidFunction(fn *ast.FunctionNode) bool {
	if fn == nil || len(fn.Body) == 0 {
		return false
	}
	hasReturn := false
	for _, node := range fn.Body {
		if _, ok := node.(*ast.ReturnNode); !ok {
			return false
		}
		hasReturn = true
	}
	return hasReturn
}

func missingReturnValue(fn *ast.FunctionNode, class *ast.ClassNode, filename string, typeCtx FileTypeContext, ctx *AnalysisContext) bool {
	declared := declaredFunctionReturnTypeInClass(fn, class, typeCtx)
	if fn == nil || declared.IsEmpty() || declared.String() == "void" || declared.String() == "never" || hasModifier(fn.Modifiers, "abstract") || functionContainsYield(fn) {
		return false
	}
	return functionMayFallThrough(fn, filename, ctx, analysisFunctionScope(ctx, class, fn, typeCtx))
}

func functionMayFallThrough(fn *ast.FunctionNode, filename string, ctx *AnalysisContext, scope *functionScope) bool {
	if fn == nil {
		return false
	}
	if ctx != nil && ctx.Flow != nil {
		if flowScope, ok := FlowScopeKeyForNode(filename, "function", fn, fn.Body); ok {
			if mayFallThrough, found := ctx.Flow.ScopeMayFallThrough(flowScope); found {
				return mayFallThrough && !statementsTerminateWithContext(fn.Body, scope, ctx)
			}
		}
	}
	return !statementsTerminateWithContext(fn.Body, scope, ctx)
}

func functionContainsYield(fn *ast.FunctionNode) bool {
	containsYield := false
	walkAll([]ast.Node{fn}, func(node ast.Node, _ *ast.ClassNode, currentFn *ast.FunctionNode, _ FileTypeContext) {
		if _, ok := node.(*ast.YieldNode); ok && currentFn == fn {
			containsYield = true
		}
	})
	return containsYield
}

func collectObservedReturns(filename string, nodes []ast.Node, scope *functionScope, ctx *AnalysisContext) []observedReturn {
	return collectObservedReturnsUsing(filename, nodes, scope, ctx, inferReturnTypeWithFacts)
}

func inferReturnTypeWithFacts(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	inferred, authoritativeFact := inferTypeWithFactSource(filename, expr, scope, ctx)
	if variable, ok := expr.(*ast.VariableNode); ok && scope != nil {
		if contextual, found := scope.variable(variable.Name); found && !contextual.IsEmpty() {
			_, inferredStringLiteral := singleStringLiteralValue(inferred)
			if inferred.IsEmpty() || (inferred.hasBuiltin("string") || inferredStringLiteral) && typeGuaranteesNonEmptyString(contextual) || inferred.hasBuiltin("int") && contextual.hasAnyIntegerRefinement() || inferred.Accepts(contextual) && !contextual.Accepts(inferred) {
				inferred = contextual
			}
		}
	}
	if inferred.hasStringLiteralAtom() {
		return inferred
	}
	if authoritativeFact {
		return inferred
	}
	switch node := expr.(type) {
	case *ast.StringLiteral:
		if isPlainStringType(inferred) {
			return stringLiteralType(node.Value)
		}
	case *ast.StringNode:
		if isPlainStringType(inferred) {
			return stringLiteralType(node.Value)
		}
	}
	if refined := refineLiteralEmptiness(expr, inferred); !refined.IsEmpty() {
		return refined
	}
	if expr != nil {
		switch node := expr.(type) {
		case *ast.IntegerLiteral:
			if inferred.hasBuiltin("int") && len(inferred.atoms) == 1 {
				return ParseType(strconv.FormatInt(node.Value, 10))
			}
		case *ast.IntegerNode:
			if inferred.hasBuiltin("int") && len(inferred.atoms) == 1 {
				return ParseType(strconv.FormatInt(node.Value, 10))
			}
		case *ast.TernaryExpr:
			trueScope := scopeForConditionTrue(scope, node.Condition, ctx)
			ifTrue := inferBranchExpressionType(node.IfTrue, trueScope, ctx)
			if node.IfTrue == nil || node.IfTrue == node.Condition {
				ifTrue = inferBranchExpressionType(node.Condition, trueScope, ctx).withoutBuiltin("false").withoutBuiltin("null")
			}
			falseScope := scopeForConditionFalse(scope, node.Condition, ctx)
			return unionInferredTypes(ifTrue, inferBranchExpressionType(node.IfFalse, falseScope, ctx))
		}
	}
	return inferred
}

func inferBranchExpressionType(expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	inferred := inferType(expr, scope, ctx)
	switch node := expr.(type) {
	case *ast.IntegerLiteral:
		if inferred.hasBuiltin("int") && len(inferred.atoms) == 1 {
			return ParseType(strconv.FormatInt(node.Value, 10))
		}
	case *ast.IntegerNode:
		if inferred.hasBuiltin("int") && len(inferred.atoms) == 1 {
			return ParseType(strconv.FormatInt(node.Value, 10))
		}
	case *ast.StringLiteral:
		if isPlainStringType(inferred) {
			return stringLiteralType(node.Value)
		}
	case *ast.StringNode:
		if isPlainStringType(inferred) {
			return stringLiteralType(node.Value)
		}
	}
	return inferred
}

func collectObservedReturnsUsing(filename string, nodes []ast.Node, scope *functionScope, ctx *AnalysisContext, infer expressionTypeInferer) []observedReturn {
	var returns []observedReturn
	for _, n := range nodes {
		switch n := n.(type) {
		case *ast.ExpressionStmt:
			applyExpressionStmtVarDocBefore(scope, n)
			applyExpressionStmtScope(scope, n, ctx)
		case *ast.ReturnNode:
			typ := infer(filename, n.Expr, scope, ctx)
			if n.PHPDoc != nil && n.PHPDoc.VarType != "" && scope != nil {
				applies := n.PHPDoc.VarName == ""
				if variable, ok := n.Expr.(*ast.VariableNode); ok && variable.Name == n.PHPDoc.VarName {
					applies = true
				}
				if applies {
					raw := expandPHPDocTypeAliases(n.PHPDoc.VarType, scope.typeAliases)
					normalized := normalizeTemplateAwareType(raw, scope.typeCtx, scopeTemplateNames(scope))
					if _, rangeType := parseIntegerRange(raw); rangeType {
						// Integer-range assertion normalization is deferred until
						// declaration and expression ranges share the same representation.
						normalized = ""
					}
					if asserted := ParseType(normalized); !asserted.IsEmpty() {
						typ = asserted
					}
				}
			}
			returns = append(returns, observedReturn{Type: typ, Pos: n.GetPos(), Expr: n.Expr})
		case *ast.AssignmentNode:
			applyAssignmentScope(scope, n, ctx)
		case *ast.IfNode:
			thenScope := scopeForConditionTrue(scope, n.Condition, ctx)
			returns = append(returns, collectObservedReturnsUsing(filename, n.Body, thenScope, ctx, infer)...)
			elseifScopes := make([]*functionScope, len(n.ElseIfs))
			for i, elseif := range n.ElseIfs {
				elseifScopes[i] = scopeForConditionTrue(scope, elseif.Condition, ctx)
				returns = append(returns, collectObservedReturnsUsing(filename, elseif.Body, elseifScopes[i], ctx, infer)...)
			}
			var elseScope *functionScope
			if n.Else != nil {
				elseScope = scopeForConditionFalse(scope, n.Condition, ctx)
				returns = append(returns, collectObservedReturnsUsing(filename, n.Else.Body, elseScope, ctx, infer)...)
			}
			finishIfNodeScope(scope, n, thenScope, elseifScopes, elseScope, ctx)
		case *ast.BlockNode:
			returns = append(returns, collectObservedReturnsUsing(filename, n.Statements, scope.clone(), ctx, infer)...)
		case *ast.WhileNode:
			returns = append(returns, collectObservedReturnsUsing(filename, n.Body, scopeForConditionTrue(scope, n.Condition, ctx), ctx, infer)...)
		case *ast.DoWhileNode:
			loopScope := scope.clone()
			returns = append(returns, collectObservedReturnsUsing(filename, n.Body, loopScope, ctx, infer)...)
			for name := range doWhileStraightLineAssignments(n.Body) {
				if typ, ok := loopScope.variable(name); ok {
					scope.setVariable(name, typ)
				}
			}
		case *ast.ForNode:
			for _, expression := range n.Init {
				applyExpressionScope(scope, expression, ctx)
			}
			returns = append(returns, collectObservedReturnsUsing(filename, n.Body, scope.clone(), ctx, infer)...)
		case *ast.ForeachNode:
			loopScope := scope.clone()
			applyForeachIterationTypes(loopScope, n, ctx, filename)
			returns = append(returns, collectObservedReturnsUsing(filename, n.Body, loopScope, ctx, infer)...)
			joinLoopAssignedVariables(scope, loopScope)
		}
	}
	return returns
}

// doWhileStraightLineAssignments returns variables assigned by every execution
// of a straight-line do/while body. Unlike while/foreach bodies, a do/while body
// runs at least once, so these assignments are available after the loop.
func doWhileStraightLineAssignments(nodes []ast.Node) map[string]struct{} {
	assigned := make(map[string]struct{})
	for _, node := range nodes {
		var expression ast.Node
		switch statement := node.(type) {
		case *ast.ExpressionStmt:
			expression = statement.Expr
		case *ast.AssignmentNode:
			expression = statement
		default:
			return nil
		}
		assignment, ok := expression.(*ast.AssignmentNode)
		if !ok {
			continue
		}
		if variable, ok := assignment.Left.(*ast.VariableNode); ok {
			assigned[variable.Name] = struct{}{}
		}
	}
	return assigned
}

func inferTypeWithFacts(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	inferred, _ := inferTypeWithFactSource(filename, expr, scope, ctx)
	return inferred
}

func inferTypeWithFactSource(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) (Type, bool) {
	if filename != "" && expr != nil && ctx != nil && ctx.Facts != nil {
		start, end := expr.GetPos(), expr.GetEndPos()
		if end.Offset > start.Offset {
			key := SemanticFactKey{
				File:        filename,
				StartOffset: start.Offset,
				EndOffset:   end.Offset,
				Kind:        FactKindInferredType,
			}
			// fact.Type was already fully resolved when the fact was
			// generated (see addGeneratedInferredTypeFact); re-running it
			// through normalizeTypeWithContext here would treat an
			// already-qualified name (e.g. "RGTenantConnection\ExtendedPdo")
			// as relative and incorrectly prepend the current namespace.
			if fact, ok := ctx.Facts.Fact(key); ok && strings.TrimSpace(fact.Type) != "" {
				if inferred := ParseType(fact.Type); !inferred.IsEmpty() {
					generated := false
					if reader, ok := ctx.Facts.(interface{ generatedInferredTypeFact(SemanticFactKey) bool }); ok {
						generated = reader.generatedInferredTypeFact(key)
					}
					return inferred, !generated
				}
			}

			// Check for narrowed-type facts (e.g., from instanceof checks)
			narrowedKey := SemanticFactKey{
				File:        filename,
				StartOffset: start.Offset,
				EndOffset:   end.Offset,
				Kind:        FactKindNarrowed,
			}
			if narrowedFact, ok := ctx.Facts.Fact(narrowedKey); ok && strings.TrimSpace(narrowedFact.Type) != "" {
				narrowedType := narrowedFact.Type
				if scope != nil {
					narrowedType = normalizeTypeWithContext(narrowedType, scope.typeCtx)
				}
				if narrowed := ParseType(narrowedType); !narrowed.IsEmpty() {
					return narrowed, false
				}
			}
		}
	}
	return inferType(expr, scope, ctx), false
}

// inferType determines a simple type label for a given AST node.
// Kept lean; detailed cases are delegated to helpers to reduce complexity.
func inferType(expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	switch n := expr.(type) {
	case *ast.FunctionCallNode:
		return inferFunctionCallType(n, scope, ctx)
	case *ast.MethodCallNode:
		return inferMethodCallType(n, scope, ctx)
	case *ast.NewNode:
		return inferNewTypeWithScope(n, scope)
	case *ast.FunctionNode, *ast.ArrowFunctionNode:
		return ParseType("Closure")
	case *ast.PropertyFetchNode:
		return inferPropertyFetchType(n, scope, ctx)
	case *ast.ClassConstFetchNode:
		return inferClassConstFetchType(n, scope, ctx)
	case *ast.ArrayAccessNode:
		if field := lookupArrayShapeField(arrayShapeFieldsOf(n.Var, scope, ctx), n.Index, scope); !field.typ.IsEmpty() {
			return field.typ
		}
		if variable, ok := n.Var.(*ast.VariableNode); ok && scope != nil {
			if instance, found := scope.genericContext[variable.Name]; found {
				if _, value, iterable := iterableTypesFromGeneric(instance); iterable && !value.IsEmpty() {
					return value
				}
			}
		}
		if _, value, ok := iterableTypesFromInferred(inferType(n.Var, scope, ctx)); ok && !value.IsEmpty() {
			return value
		}
		return MixedType()
	case *ast.ConcatNode:
		if expressionHasGuaranteedNonEmptyStringPart(n, scope, ctx) {
			return ParseType("non-empty-string")
		}
		return ParseType("string")
	case *ast.InterpolatedStringLiteral:
		if expressionHasGuaranteedNonEmptyStringPart(n, scope, ctx) {
			return ParseType("non-empty-string")
		}
		return ParseType("string")
	case *ast.ExpressionStmt:
		return inferType(n.Expr, scope, ctx)
	case *ast.TypeCastNode:
		if asciiLowerIdent(n.Type) == "string" && typeContainsOnlyNumericAtoms(inferType(n.Expr, scope, ctx)) {
			return ParseType("numeric-string")
		}
		return ParseType(n.Type)
	case *ast.TernaryExpr:
		trueScope := scopeForConditionTrue(scope, n.Condition, ctx)
		ifTrue := inferBranchExpressionType(n.IfTrue, trueScope, ctx)
		if n.IfTrue == nil || n.IfTrue == n.Condition {
			ifTrue = inferType(n.Condition, trueScope, ctx).withoutBuiltin("false").withoutBuiltin("null")
		}
		return unionInferredTypes(ifTrue, inferBranchExpressionType(n.IfFalse, scopeForConditionFalse(scope, n.Condition, ctx), ctx))
	case *ast.UnaryExpr:
		switch n.Operator {
		case "clone":
			return inferType(n.Operand, scope, ctx)
		case "!":
			return ParseType("bool")
		case "+", "-":
			operandType := inferType(n.Operand, scope, ctx)
			if name, ok := singleCompoundBuiltin(operandType); ok && isNumericCompoundType(name) {
				return operandType
			}
			return MixedType()
		}
		if t := inferNodeKindType(n); t != "" {
			return ParseType(t)
		}
		return ParseType(inferFallbackType(n))
	case *ast.BinaryExpr:
		if n.Operator == "." && expressionHasGuaranteedNonEmptyStringPart(n, scope, ctx) {
			return ParseType("non-empty-string")
		}
		if n.Operator == "??" {
			return unionInferredTypes(inferType(n.Left, scope, ctx).withoutBuiltin("null"), inferType(n.Right, scope, ctx))
		}
		if result, valid, known := binaryOperationResult(n.Operator, inferType(n.Left, scope, ctx), inferType(n.Right, scope, ctx)); known {
			if valid {
				return result
			}
			return MixedType()
		}
		if t := inferNodeKindType(n); t != "" {
			return ParseType(t)
		}
		return ParseType(inferFallbackType(n))
	case *ast.MatchNode:
		armTypes := make([]Type, 0, len(n.Arms))
		for _, arm := range n.Arms {
			armScope := scope
			if isTrueLiteralExpression(n.Condition) && len(arm.Conditions) == 1 {
				armScope = scopeForConditionTrue(scope, arm.Conditions[0], ctx)
			}
			armTypes = append(armTypes, inferBranchExpressionType(arm.Body, armScope, ctx))
		}
		return unionInferredTypes(armTypes...)
	case *ast.VariableNode:
		if scope != nil {
			if t, ok := scope.variable(n.Name); ok {
				return t
			}
		}
		return MixedType()
	case nil:
		return ParseType("void")
	default:
		if t := inferNodeKindType(n); t != "" {
			return ParseType(t)
		}
		return ParseType(inferFallbackType(n))
	}
}

func typeContainsOnlyNumericAtoms(typ Type) bool {
	if len(typ.atoms) == 0 {
		return false
	}
	for _, atom := range typ.atoms {
		if atom.key == "float" || atom.key == "numeric-string" || atom.key == "non-empty-numeric-string" {
			continue
		}
		if _, ok := integerAtomInterval(atom); ok {
			continue
		}
		return false
	}
	return true
}

func isTrueLiteralExpression(expr ast.Node) bool {
	switch node := expr.(type) {
	case *ast.BooleanLiteral:
		return node.Value
	case *ast.BooleanNode:
		return node.Value
	default:
		return false
	}
}

func expressionHasGuaranteedNonEmptyStringPart(expr ast.Node, scope *functionScope, ctx *AnalysisContext) bool {
	switch node := expr.(type) {
	case *ast.StringLiteral:
		return node.Value != ""
	case *ast.StringNode:
		return node.Value != ""
	case *ast.ConcatNode:
		for _, part := range node.Parts {
			if expressionHasGuaranteedNonEmptyStringPart(part, scope, ctx) {
				return true
			}
		}
		return false
	case *ast.BinaryExpr:
		if node.Operator == "." {
			return expressionHasGuaranteedNonEmptyStringPart(node.Left, scope, ctx) || expressionHasGuaranteedNonEmptyStringPart(node.Right, scope, ctx)
		}
	case *ast.InterpolatedStringLiteral:
		for _, part := range node.Parts {
			if expressionHasGuaranteedNonEmptyStringPart(part, scope, ctx) {
				return true
			}
		}
	case *ast.ArrayAccessNode:
		if stringOffsetIsKnownNonEmpty(node, scope, ctx) {
			return true
		}
	default:
		typ := inferType(expr, scope, ctx)
		if typeGuaranteesNonEmptyString(typ) {
			return true
		}
		if enumValuePropertyHasNonEmptyCases(expr, scope, ctx) {
			return true
		}
	}
	return false
}

func stringOffsetIsKnownNonEmpty(node *ast.ArrayAccessNode, scope *functionScope, ctx *AnalysisContext) bool {
	if node == nil || node.Index == nil {
		return false
	}
	base, ok := singleStringLiteralValue(inferType(node.Var, scope, ctx))
	if !ok || base == "" {
		return false
	}
	index := inferType(node.Index, scope, ctx)
	if len(index.alternatives) != 1 || len(index.atoms) != 1 {
		return false
	}
	for _, atom := range index.atoms {
		interval, ok := integerAtomInterval(atom)
		if !ok || interval.lowerUnbounded || interval.upperUnbounded || interval.lower < 0 || interval.upper >= int64(len(base)) {
			return false
		}
		return true
	}
	return false
}

func typeGuaranteesNonEmptyString(typ Type) bool {
	if typ.hasBuiltin("non-empty-string") {
		return true
	}
	if value, ok := singleStringLiteralValue(typ); ok {
		return value != ""
	}
	return typ.hasOnlyNonEmptyStringLiteralAtoms()
}

func enumValuePropertyHasNonEmptyCases(expr ast.Node, scope *functionScope, ctx *AnalysisContext) bool {
	property, ok := expr.(*ast.PropertyFetchNode)
	if !ok || property.Property != "value" || ctx == nil || ctx.Resolver == nil {
		return false
	}
	className, ok := inferType(property.Object, scope, ctx).SingleClassName()
	if !ok {
		return false
	}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok || class.Kind != "enum" {
		return false
	}
	valueProperty, ok := ctx.Resolver.ResolveProperty(className, "value")
	if !ok || valueProperty.ValueType == "" {
		return false
	}
	return ParseType(valueProperty.ValueType).hasOnlyNonEmptyStringLiteralAtoms()
}

func singleStringLiteralValue(typ Type) (string, bool) {
	if len(typ.atoms) != 1 {
		return "", false
	}
	for key := range typ.atoms {
		if strings.HasPrefix(key, "string-literal:") {
			return strings.TrimPrefix(key, "string-literal:"), true
		}
	}
	return "", false
}

// inferFunctionCallType handles indexed and known built-in function return types.
func inferFunctionCallType(n *ast.FunctionCallNode, scope *functionScope, ctx *AnalysisContext) Type {
	if n == nil || n.Name == nil {
		return MixedType()
	}
	if typ, ok := inferStaticMethodCallType(n, scope, ctx); ok {
		return typ
	}
	if returnType := inferCallableInvocationReturn(n.Name, scope, ctx); !returnType.IsEmpty() {
		return returnType
	}
	if name := functionCallName(n); name != "" && ctx != nil && ctx.Resolver != nil {
		var typeCtx FileTypeContext
		if scope != nil {
			typeCtx = scope.typeCtx
		}
		resolvedName := resolveFunctionNameForCall(name, typeCtx, ctx)
		if function, ok := resolveFunctionView(ctx.Resolver, resolvedName); ok && strings.TrimSpace(function.ReturnType) != "" {
			args := n.Args
			if len(function.TemplateParams) != 0 {
				args = expandLiteralArgumentSpreads(args)
			}
			bindings := bindCallSiteFunctionTemplates(function, args, scope, ctx)
			conditionalType := ApplyTemplateBindings(function.ConditionalReturnType, bindings)
			if conditional := phpDocConditionalReturnTypeForCall(conditionalType, function.Params, args, scope, ctx); !conditional.IsEmpty() {
				return conditional
			}
			return ParseType(ApplyTemplateBindings(function.ReturnType, bindings))
		}
	}
	if id, ok := n.Name.(*ast.IdentifierNode); ok {
		// Normalize FQFN: trim leading backslashes and namespaces
		name := strings.TrimLeft(id.Value, "\\")
		if idx := strings.LastIndex(name, "\\"); idx != -1 {
			name = name[idx+1:]
		}
		name = asciiLowerIdent(name)
		switch name {
		case "implode", "join", "sprintf", "json_encode", "strval":
			return ParseType("string")
		}
	}
	return MixedType()
}

// bindCallSiteFunctionTemplates binds direct and structurally nested templates
// from known argument types, as well as the return template of callable parameters.
// Unresolved templates use their bound (or mixed), never a fabricated class.
func bindCallSiteFunctionTemplates(function ResolvedFunction, args []ast.Node, scope *functionScope, ctx *AnalysisContext) map[string]string {
	if len(function.TemplateParams) == 0 {
		return nil
	}
	declared := make(map[string]string, len(function.TemplateParams))
	for i, name := range function.TemplateParams {
		bound := "mixed"
		if i < len(function.TemplateBounds) && strings.TrimSpace(function.TemplateBounds[i]) != "" {
			bound = function.TemplateBounds[i]
		}
		declared[name] = bound
	}
	for name, actual := range inferDeclaredCallSiteTemplates(function.Params, args, scope, ctx, declared) {
		declared[name] = actual.String()
	}
	return declared
}

func inferDeclaredCallSiteTemplates(params []ResolvedParam, args []ast.Node, scope *functionScope, ctx *AnalysisContext, declared map[string]string) map[string]Type {
	if len(declared) == 0 {
		return nil
	}
	inferred := make(map[string]Type)
	next := 0
	for _, arg := range args {
		if _, unpacked := arg.(*ast.UnpackedArgumentNode); unpacked {
			break
		}
		index := -1
		if named, ok := arg.(*ast.NamedArgumentNode); ok {
			for i, param := range params {
				if param.Name == named.Name {
					index = i
					break
				}
			}
		} else if next < len(params) {
			index = next
			if !params[index].IsVariadic {
				next++
			}
		}
		if index < 0 {
			continue
		}
		param := params[index]
		name := strings.TrimSpace(param.Type)
		var actual Type
		if _, ok := declared[name]; ok {
			actual = inferArgumentTypeWithFacts("", argumentValue(arg), scope, ctx)
		} else {
			if instance, ok := parseExactGenericTypeFromString(param.Type); ok && strings.EqualFold(instance.ClassName, "class-string") && len(instance.TypeArguments) == 1 {
				if template, isDeclared := declaredTemplateKey(instance.TypeArguments[0], declared); isDeclared {
					if className, known := classNameFromClassStringArgument(argumentValue(arg), scope); known {
						mergeCallSiteTemplate(inferred, template, ParseType(className))
					}
					continue
				}
			}
			name = param.CallableReturnType
			if _, ok := declared[name]; !ok {
				inferStructuredCallSiteTemplates(param.Type, argumentValue(arg), scope, ctx, declared, inferred)
				continue
			}
			actual = inferCallableInvocationReturn(argumentValue(arg), scope, ctx)
		}
		mergeCallSiteTemplate(inferred, name, actual)
	}
	for name, actual := range inferred {
		bound := strings.TrimSpace(declared[name])
		if bound != "" && !strings.EqualFold(bound, "mixed") &&
			!phpDocTypeIsSubtype(actual.String(), bound, fileTypeContextForScope(scope), ctx) {
			inferred[name] = callSiteTemplateArgumentType(bound, scope)
		}
	}
	return inferred
}

const callSiteTemplateInferenceDepthLimit = 32

func parseNullableCallSiteGeneric(raw string) (GenericInstance, bool) {
	instance, _, ok := callSiteGenericArm(raw)
	return instance, ok
}

// callSiteGenericArm accepts exactly one generic arm and optional null.
// Other unions may bind the same template in multiple ways. Keep the null
// marker so a nested actual argument cannot silently drop it against a
// non-null parameter.
func callSiteGenericArm(raw string) (instance GenericInstance, nullable, ok bool) {
	parts := splitTopLevelTypesMulti(raw, '|')
	if parts == nil {
		param := strings.TrimSpace(raw)
		nullable = strings.HasPrefix(param, "?")
		instance, ok = parseExactGenericTypeFromString(strings.TrimSpace(strings.TrimPrefix(param, "?")))
		return
	}
	if len(parts) == 2 {
		for i, part := range parts {
			if strings.EqualFold(strings.TrimSpace(part), "null") {
				instance, ok = parseExactGenericTypeFromString(stripBalancedOuterTypeParens(strings.TrimSpace(parts[1-i])))
				return instance, true, ok
			}
		}
	}
	return GenericInstance{}, false, false
}

func inferStructuredCallSiteTemplates(raw string, expr ast.Node, scope *functionScope, ctx *AnalysisContext, declared map[string]string, inferred map[string]Type) {
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	expected, ok := parseNullableCallSiteGeneric(raw)
	if !ok {
		return
	}
	actual, ok := genericContextForArgument(expr, scope)
	if !ok {
		actual, ok = literalListCallSiteContext(expr, expected, declared)
		if !ok {
			return
		}
	}

	inferMatchedCallSiteTemplates(expected, actual, scope, ctx, declared, inferred, 0)
}

// literalListCallSiteContext recovers a value type only from small non-empty
// literals with implicit sequential keys and entirely known scalar values.
// Do not learn from partial values: skipping an unknown item could narrow the
// template to a type that the argument does not actually guarantee.
func literalListCallSiteContext(expr ast.Node, expected GenericInstance, declared map[string]string) (GenericInstance, bool) {
	literal, ok := expr.(*ast.ArrayNode)
	if !ok || literal == nil || len(literal.Elements) == 0 || len(literal.Elements) > 32 || len(expected.TypeArguments) != 1 {
		return GenericInstance{}, false
	}
	switch genericIterableBaseName(expected.ClassName) {
	case "array", "non-empty-array", "list", "non-empty-list":
		// A list with implicit integer keys fits these unary value types.
	default:
		return GenericInstance{}, false
	}
	if _, ok := declaredTemplateKey(expected.TypeArguments[0], declared); !ok {
		return GenericInstance{}, false
	}
	values := make([]string, 0, len(literal.Elements))
	for _, element := range literal.Elements {
		item, ok := element.(*ast.ArrayItemNode)
		if !ok || item == nil || item.Key != nil || item.Unpack || item.ByRef {
			return GenericInstance{}, false
		}
		switch value := item.Value.(type) {
		case *ast.StringLiteral:
			if len(value.Value) > 256 {
				return GenericInstance{}, false
			}
		case *ast.StringNode:
			if len(value.Value) > 256 {
				return GenericInstance{}, false
			}
		}
		typ := constantValueLiteralType(item.Value)
		if typ == "" || typ == "array" {
			return GenericInstance{}, false
		}
		values = append(values, typ)
	}
	return GenericInstance{ClassName: "non-empty-list", TypeArguments: []string{strings.Join(values, "|")}}, true
}

func inferMatchedCallSiteTemplates(expected, actual GenericInstance, scope *functionScope, ctx *AnalysisContext, declared map[string]string, inferred map[string]Type, depth int) {
	if depth >= callSiteTemplateInferenceDepthLimit {
		return
	}

	expectedArgs, actualArgs, ok := matchingCallSiteGenericArguments(expected, actual, fileTypeContextForScope(scope), ctx)
	if !ok {
		return
	}
	for index := range expectedArgs {
		expectedArg := stripBalancedOuterTypeParens(strings.TrimSpace(expectedArgs[index]))
		actualArg := stripBalancedOuterTypeParens(strings.TrimSpace(actualArgs[index]))
		if name, isTemplate := declaredTemplateKey(expectedArg, declared); isTemplate {
			mergeCallSiteTemplate(inferred, name, callSiteTemplateArgumentType(actualArg, scope))
			continue
		}
		expectedNested, expectedNullable, expectedOK := callSiteGenericArm(expectedArg)
		if !expectedOK {
			continue
		}
		actualNested, actualNullable, actualOK := callSiteGenericArm(actualArg)
		if !actualOK || (actualNullable && (!expectedNullable || !matchingNullableCallSiteLists(expectedNested, actualNested))) {
			continue
		}
		inferMatchedCallSiteTemplates(expectedNested, actualNested, scope, ctx, declared, inferred, depth+1)
	}
}

// Keep bilateral null handling at the known unary list boundary. Resolved
// parameter PHPDoc may normalize list<T> to array<T>. A known list fits this
// unary array arm, but the converse and unconstrained key projections do not.
func matchingNullableCallSiteLists(expected, actual GenericInstance) bool {
	if len(expected.TypeArguments) != 1 || len(actual.TypeArguments) != 1 {
		return false
	}
	actualBase := genericIterableBaseName(actual.ClassName)
	if actualBase != "list" && actualBase != "non-empty-list" {
		return false
	}
	switch genericIterableBaseName(expected.ClassName) {
	case "list", "array":
		return true
	case "non-empty-list", "non-empty-array":
		return actualBase == "non-empty-list"
	default:
		return false
	}
}

func matchingCallSiteGenericArguments(expected, actual GenericInstance, ft FileTypeContext, ctx *AnalysisContext) ([]string, []string, bool) {
	if isBuiltinArrayGeneric(expected.ClassName) && isBuiltinArrayGeneric(actual.ClassName) {
		return iterableTemplateArguments(expected, actual)
	}
	if !samePHPDocClass(expected.ClassName, actual.ClassName, ft, ctx) {
		inherited, ok := inheritedPHPDocGeneric(actual, expected.ClassName, ft, ctx, 0, make(map[string]struct{}))
		if !ok {
			return nil, nil, false
		}
		actual = inherited
	}
	if len(expected.TypeArguments) != len(actual.TypeArguments) {
		return nil, nil, false
	}
	return expected.TypeArguments, actual.TypeArguments, true
}

func declaredTemplateKey(name string, declared map[string]string) (string, bool) {
	name = strings.TrimSpace(name)
	for candidate := range declared {
		if strings.EqualFold(name, candidate) {
			return candidate, true
		}
	}
	return "", false
}

func genericContextForArgument(expr ast.Node, scope *functionScope) (GenericInstance, bool) {
	variable, ok := expr.(*ast.VariableNode)
	if !ok || scope == nil {
		return GenericInstance{}, false
	}
	instance, ok := scope.genericContext[variable.Name]
	return instance, ok
}

func fileTypeContextForScope(scope *functionScope) FileTypeContext {
	if scope == nil || scope.functionScopeContext == nil {
		return FileTypeContext{}
	}
	return scope.typeCtx
}

func iterableTemplateArguments(expected, actual GenericInstance) ([]string, []string, bool) {
	expectedKey, expectedValue, expectedOK := rawIterableTemplateTypes(expected)
	actualKey, actualValue, actualOK := rawIterableTemplateTypes(actual)
	if !expectedOK || !actualOK {
		return nil, nil, false
	}
	if len(expected.TypeArguments) == 1 {
		return expected.TypeArguments, []string{actualValue}, true
	}
	if len(expected.TypeArguments) == 2 {
		return []string{expectedKey, expectedValue}, []string{actualKey, actualValue}, true
	}
	return nil, nil, false
}

// Preserve the PHPDoc expression while projecting iterable keys and values.
// Converting to Type at this point can erase the structure needed by recursive
// template matching (for example the inner list in list<list<string>>).
func rawIterableTemplateTypes(instance GenericInstance) (key, value string, ok bool) {
	args := instance.TypeArguments
	if len(args) == 0 {
		return "", "", false
	}
	switch genericIterableBaseName(instance.ClassName) {
	case "list", "non-empty-list":
		return "int", args[0], true
	default:
		if len(args) == 1 {
			return "mixed", args[0], true
		}
		return args[0], args[1], true
	}
}

func mergeCallSiteTemplate(inferred map[string]Type, name string, actual Type) {
	name = strings.TrimSpace(name)
	if name == "" || actual.IsEmpty() {
		return
	}
	if previous, ok := inferred[name]; ok {
		actual = unionInferredTypes(previous, actual)
	}
	inferred[name] = actual
}

func callSiteTemplateArgumentType(raw string, scope *functionScope) Type {
	raw = strings.TrimSpace(raw)
	if scope != nil && scope.functionScopeContext != nil {
		if bound, declared := scope.templateBounds[asciiLowerIdent(raw)]; declared {
			if strings.TrimSpace(bound) == "" {
				return MixedType()
			}
			return ParseType(bound)
		}
	}
	return ParseType(raw)
}

func inferStaticMethodCallType(call *ast.FunctionCallNode, scope *functionScope, ctx *AnalysisContext) (Type, bool) {
	if call == nil || ctx == nil || ctx.Resolver == nil {
		return Type{}, false
	}
	var className, methodName string
	switch access := call.Name.(type) {
	case *ast.ClassConstFetchNode:
		if access.ConstExpr != nil || access.Const == "" || strings.EqualFold(access.Const, "class") || strings.HasPrefix(access.Const, "$") {
			return Type{}, false
		}
		className, methodName = access.Class, access.Const
	case *ast.IdentifierNode:
		if separator := strings.LastIndex(access.Value, "::"); separator >= 0 {
			className, methodName = access.Value[:separator], access.Value[separator+2:]
		}
	case *ast.Identifier:
		if separator := strings.LastIndex(access.Name, "::"); separator >= 0 {
			className, methodName = access.Name[:separator], access.Name[separator+2:]
		}
	}
	if className == "" || methodName == "" || strings.EqualFold(methodName, "class") || strings.HasPrefix(methodName, "$") {
		return Type{}, false
	}
	var typeCtx FileTypeContext
	var currentClass *ast.ClassNode
	if scope != nil {
		typeCtx = scope.typeCtx
		currentClass = &ast.ClassNode{Name: scope.className}
	}
	className = resolveClassLikeForCall(className, currentClass, typeCtx, ctx)
	method, ok := ctx.Resolver.ResolveMethod(className, methodName)
	if !ok {
		return Type{}, false
	}
	bindings := bindCallSiteMethodTemplates(method, call.Args, scope, ctx, "")
	return inferredMethodReturnTypeForCall(method, className, ctx, bindings, classTemplatePreserveSet(scope, ctx), call.Args, scope), true
}

func phpDocConditionalReturnTypeForCall(raw string, params []ResolvedParam, args []ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	conditional, ok := parsePHPDocConditionalType(raw)
	if !ok {
		return EmptyType()
	}
	parameterIndex := -1
	for index := range params {
		if params[index].Name == conditional.variable {
			parameterIndex = index
			break
		}
	}
	if parameterIndex < 0 {
		return EmptyType()
	}

	var argument ast.Node
	position := 0
	for _, node := range expandLiteralArgumentSpreads(args) {
		if named, ok := node.(*ast.NamedArgumentNode); ok {
			if named.Name == conditional.variable {
				argument = named.Value
				break
			}
			continue
		}
		if _, unpacked := node.(*ast.UnpackedArgumentNode); unpacked {
			// An unresolved spread may supply the parameter.
			return EmptyType()
		}
		if position == parameterIndex {
			argument = argumentValue(node)
			break
		}
		position++
	}
	// Literal booleans already carry all the information these predicates
	// need. Skip type inference, predicate parsing, and assignability checks.
	if literal, ok := argument.(*ast.BooleanLiteral); ok {
		switch conditional.tested {
		case "true":
			return conditional.branch(literal.Value)
		case "false":
			return conditional.branch(!literal.Value)
		case "bool":
			return conditional.branch(true)
		}
	}
	var actual Type
	if argument != nil {
		actual = inferType(argument, scope, ctx)
	} else {
		param := params[parameterIndex]
		if !param.HasDefault || param.DefaultValueType == "" {
			return EmptyType()
		}
		actual = ParseType(param.DefaultValueType)
	}
	var typeCtx FileTypeContext
	if scope != nil {
		typeCtx = scope.typeCtx
	}
	if !phpDocConditionalTestTypesAreKnown(conditional.tested, typeCtx, ctx) {
		return EmptyType()
	}
	tested := ParseType(conditional.tested)
	if !actual.IsEmpty() && !actual.hasBuiltin("mixed") && !tested.IsEmpty() {
		if tested.AcceptsWithContext(actual, scope, ctx) {
			return conditional.branch(true)
		}
		if !actual.AcceptsWithContext(tested, scope, ctx) && !hasPartialBooleanPredicateMatch(actual, conditional.tested) {
			return conditional.branch(false)
		}
	}
	return ParseType(conditional.thenType + "|" + conditional.elseType)
}

// Neither direction of assignability captures the overlap between bool
// and a union such as true|int. Keep both branches for these simple unions.
func hasPartialBooleanPredicateMatch(actual Type, predicate string) bool {
	return predicate == "bool" && len(actual.alternatives) > 1 &&
		(actual.hasBuiltin("true") || actual.hasBuiltin("false")) &&
		!actual.hasIntersectionAlternative()
}

func phpDocConditionalTestTypesAreKnown(raw string, typeCtx FileTypeContext, ctx *AnalysisContext) bool {
	// Built-in predicates need neither PHPDoc name normalization nor class lookup.
	if _, builtin := builtinTypeNames[raw]; builtin {
		return true
	}
	for _, name := range referencedClassTypes(raw, typeCtx) {
		if ctx == nil || ctx.Resolver == nil {
			return false
		}
		if _, known := resolveClassView(ctx.Resolver, name); !known {
			return false
		}
	}
	if instance, ok := parseExactGenericTypeFromString(raw); ok {
		for _, argument := range instance.TypeArguments {
			if !phpDocConditionalTestTypesAreKnown(argument, typeCtx, ctx) {
				return false
			}
		}
	}
	return true
}

func inferCallableInvocationReturn(expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	switch callable := expr.(type) {
	case *ast.VariableNode:
		if scope != nil {
			return scope.callableSignatures[callable.Name].returnType
		}
	case *ast.ArrayAccessNode:
		return inferArrayShapeCallableReturn(callable, scope, ctx)
	case *ast.PropertyFetchNode:
		if object, ok := callable.Object.(*ast.VariableNode); ok && object.Name == "this" && scope != nil {
			if returnType := scope.propertyCallableReturns[callable.Property]; !returnType.IsEmpty() {
				return returnType
			}
		}
		objectType := inferType(callable.Object, scope, ctx)
		if className, ok := objectType.SingleClassName(); ok && ctx != nil && ctx.Resolver != nil {
			if property, found := ctx.Resolver.ResolveProperty(className, callable.Property); found {
				return ParseType(property.CallableReturnType)
			}
		}
	case *ast.FunctionCallNode:
		name := functionCallName(callable)
		if name != "" && ctx != nil && ctx.Resolver != nil {
			var typeCtx FileTypeContext
			if scope != nil {
				typeCtx = scope.typeCtx
			}
			if function, ok := resolveFunctionView(ctx.Resolver, resolveFunctionNameForCall(name, typeCtx, ctx)); ok {
				return ParseType(function.CallableReturnType)
			}
		}
	case *ast.MethodCallNode:
		if object, ok := callable.Object.(*ast.VariableNode); ok && object.Name == "this" && scope != nil {
			if method, found := resolveSameClassMethod(scope, callable.Method); found {
				return ParseType(method.CallableReturnType)
			}
		}
		objectType := inferType(callable.Object, scope, ctx)
		if className, ok := objectType.SingleClassName(); ok && ctx != nil && ctx.Resolver != nil {
			if method, found := ctx.Resolver.ResolveMethod(className, callable.Method); found {
				return ParseType(method.CallableReturnType)
			}
		}
	case *ast.FunctionNode, *ast.ArrowFunctionNode:
		if sig, ok := inferCallableExpressionSignature(callable, scope, ctx); ok {
			return sig.returnType
		}

	}
	return EmptyType()
}

func unionInferredTypes(types ...Type) Type {
	parts := make([]string, 0, len(types))
	for _, inferred := range types {
		if value := inferred.dnfString(); value != "" {
			parts = append(parts, value)
		}
	}
	if len(parts) == 0 {
		return EmptyType()
	}
	return ParseType(strings.Join(parts, "|"))
}

// inferNodeKindType maps concrete node kinds to simple types. Returns "" if unknown.
func inferNodeKindType(n ast.Node) string {
	switch n := n.(type) {
	case *ast.IntegerLiteral, *ast.IntegerNode:
		return "int"
	case *ast.FloatLiteral, *ast.FloatNode:
		return "float"
	case *ast.StringLiteral, *ast.InterpolatedStringLiteral, *ast.StringNode:
		return "string"
	case *ast.BooleanLiteral:
		if n.Value {
			return "true"
		}
		return "false"
	case *ast.BooleanNode:
		if n.Value {
			return "true"
		}
		return "false"
	case *ast.ArrayNode:
		return "array"
	case *ast.NullLiteral, *ast.NullNode:
		return "null"
	case *ast.VariableNode:
		return "mixed"
	}
	return ""
}

// inferFallbackType tries value-based inference as a last resort, defaulting to mixed.
func inferFallbackType(n ast.Node) string {
	if lit, ok := n.(interface{ GetValue() interface{} }); ok {
		switch lit.GetValue().(type) {
		case int, int64:
			return "int"
		case float32, float64:
			return "float"
		case string:
			return "string"
		case bool:
			return "bool"
		case nil:
			return "null"
		}
	}
	return "mixed"
}

func declaredFunctionReturnType(fn *ast.FunctionNode, typeCtx FileTypeContext) Type {
	return declaredFunctionReturnTypeInClass(fn, nil, typeCtx)
}

func declaredFunctionReturnTypeInClass(fn *ast.FunctionNode, class *ast.ClassNode, typeCtx FileTypeContext) Type {
	return declaredFunctionReturnTypeInClassWithContext(fn, class, typeCtx, nil)
}

func declaredFunctionReturnTypeInClassWithContext(fn *ast.FunctionNode, class *ast.ClassNode, typeCtx FileTypeContext, ctx *AnalysisContext) Type {
	if fn == nil {
		return EmptyType()
	}
	native := ast.TypeText(fn.ReturnType)
	templates := map[string]struct{}{}
	if class != nil && class.PHPDoc != nil {
		for _, template := range class.PHPDoc.Templates {
			templates = mergeTemplateNames(templates, []string{template.Name})
		}
	}
	if fn.PHPDoc != nil {
		for _, template := range fn.PHPDoc.Templates {
			templates = mergeTemplateNames(templates, []string{template.Name})
		}
	}
	if fn.PHPDoc != nil && fn.PHPDoc.ReturnType != "" {
		raw := collapsePHPDocConditionalType(fn.PHPDoc.ReturnType, native)
		raw = expandPHPDocTypeAliases(raw, phpDocTypeAliasBindingsForClass(class, fn.PHPDoc, typeCtx, ctx))
		if indexed, ok := resolvePHPDocIndexedTypes(raw, typeCtx); ok {
			raw = indexed
		}
		return ParseType(normalizeTemplateAwareType(raw, typeCtx, templates))
	}
	if fn.ReturnType == nil {
		return EmptyType()
	}
	// Template-bearing signatures still need the string normalizer for T atoms.
	if len(templates) > 0 {
		return ParseType(normalizeTemplateAwareType(native, typeCtx, templates))
	}
	return TypeFromAST(fn.ReturnType, typeCtx)
}

func methodReturnTypeAnnotation(fn *ast.FunctionNode) string {
	if fn == nil {
		return ""
	}
	if fn.PHPDoc != nil && fn.PHPDoc.ReturnType != "" {
		return fn.PHPDoc.ReturnType
	}
	return ast.TypeText(fn.ReturnType)
}

func newFunctionScope(class *ast.ClassNode, fn *ast.FunctionNode, typeCtx FileTypeContext) *functionScope {
	return newFunctionScopeWithContext(nil, class, fn, typeCtx)
}

func newFunctionScopeWithContext(ctx *AnalysisContext, class *ast.ClassNode, fn *ast.FunctionNode, typeCtx FileTypeContext) *functionScope {
	scope := &functionScope{
		functionScopeContext: &functionScopeContext{
			typeCtx:     typeCtx,
			typeAliases: phpDocTypeAliasBindingsForClass(class, fn.PHPDoc, typeCtx, ctx),
		},
	}

	if class != nil {
		scope.classConstantValues = classConstantLiteralValues(class)
		classData := analysisClassScopeData(ctx, class, typeCtx)
		scope.className = classData.className
		scope.propertyDecls = classData.propertyDecls
		if len(classData.properties) != 0 {
			scope.properties = rootScopeTypeLayer(classData.properties)
		}
		scope.methods = classData.methods
		scope.methodReturns = classData.methodReturns
		scope.propertyCallableReturns = classData.propertyCallableReturns
		scope.propertyArrayShapes = classData.propertyArrayShapes
		scope.methodArrayShapes = classData.methodArrayShapes
	}
	templateBounds := localTemplateBounds(class, fn, typeCtx)
	scope.templateBounds = templateBounds
	templates := phpDocTemplateNames(class, fn.PHPDoc)

	for paramIndex, paramNode := range fn.Params {
		param, ok := paramNode.(*ast.ParamNode)
		if !ok {
			continue
		}
		documentedType := ""
		if fn.PHPDoc != nil {
			documentedType = fn.PHPDoc.GetParamTypeFromPHPDoc(param.Name)
		}
		documentedType = expandPHPDocTypeAliases(documentedType, scope.typeAliases)
		paramType := TypeFromAST(param.TypeHint, typeCtx)
		if documentedType != "" {
			nativeType := ""
			if !paramType.IsEmpty() {
				nativeType = paramType.String()
			}
			paramType = ParseType(documentedParamTypePreservingNativeNull(nativeType, normalizeTemplateAwareType(documentedType, typeCtx, templates)))
		} else if inherited := inheritedMethodParameterType(ctx, scope.className, fn.Name, paramIndex, make(map[string]struct{})); inherited != "" {
			if openTemplateParamName(inherited, ctx) == "" {
				// Resolver method signatures are normalized when indexed. Resolving
				// them again in the implementation's namespace can qualify an FQN a
				// second time (for example, Vendor\Type becoming Child\Vendor\Type).
				inheritedType := ParseType(inherited)
				if paramType.IsEmpty() || paramType.Accepts(inheritedType) {
					paramType = inheritedType
				}
			}
		}
		if !paramType.IsEmpty() {
			scope.setVariable(param.Name, paramType)
			if returnType := ParseType(normalizeTemplateAwareType(rawCallableReturnType(documentedType), typeCtx, templates)); !returnType.IsEmpty() {
				scope.setCallableReturn(param.Name, returnType)
			}
			if params := resolvedCallableParamTypes(documentedType, typeCtx, phpDocTemplateNames(class, fn.PHPDoc)); len(params) > 0 {
				for i := range params {
					params[i].Type = bindCalleeSignatureType(params[i].Type, scope.className, scope.className, ctx).dnfString()
				}
				scope.setCallableParams(param.Name, params)
			}
			if fields := parseArrayShapeFields(documentedType, typeCtx); len(fields) > 0 {
				scope.setArrayShapeCallables(param.Name, fields)
			}
			if instance, ok := parseExactGenericTypeFromString(documentedType); ok && strings.EqualFold(instance.ClassName, "class-string") && len(instance.TypeArguments) == 1 {
				targetName := instance.TypeArguments[0]
				target := ""
				if bound, ok := templateBounds[asciiLowerIdent(strings.TrimSpace(targetName))]; ok {
					target = bound
				} else {
					target = normalizeTypeWithContext(targetName, typeCtx)
				}
				if className, single := ParseType(target).SingleClassName(); single {
					scope.setGenericContext(param.Name, GenericInstance{ClassName: "class-string", TypeArguments: []string{className}})
				}
			}

			// Check if param type is a generic class with declared type arguments
			if genInst, ok := parseExactGenericTypeFromString(documentedType); ok && isBuiltinArrayGeneric(genInst.ClassName) {
				scope.setGenericContext(param.Name, genInst)
			} else if genInst, ok := parseGenericTypeFromString(paramType.String()); ok {
				scope.setGenericContext(param.Name, genInst)
			} else {
				// Also check if the param type itself is a class that has generic parents
				if className, ok := paramType.SingleClassName(); ok && ctx != nil && ctx.Resolver != nil {
					if resolvedClass, ok := resolveClassView(ctx.Resolver, className); ok && len(resolvedClass.GenericParents) > 0 {
						// For now, just store the first generic parent as the primary generics
						// This handles cases like UserRepository(extends Repository<User>)
						if len(resolvedClass.GenericParents) > 0 {
							gparen := resolvedClass.GenericParents[0]
							if len(gparen.TypeArguments) > 0 {
								scope.setGenericContext(param.Name, GenericInstance{
									ClassName:     gparen.Name,
									TypeArguments: gparen.TypeArguments,
								})
							}
						}
					}
				}
			}
		}
	}

	return scope
}

func inheritedMethodParameterType(ctx *AnalysisContext, className, methodName string, paramIndex int, seen map[string]struct{}) string {
	if ctx == nil || ctx.Resolver == nil || className == "" || methodName == "" || paramIndex < 0 {
		return ""
	}
	key := asciiLowerIdent(strings.TrimPrefix(className, `\`))
	if _, exists := seen[key]; exists {
		return ""
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok {
		return ""
	}
	parents := append(append([]string(nil), class.Implements...), class.Extends...)
	for _, parent := range parents {
		method, found := ctx.Resolver.ResolveMethod(parent, methodName)
		if found && paramIndex < len(method.Params) && strings.TrimSpace(method.Params[paramIndex].Type) != "" {
			return method.Params[paramIndex].Type
		}
		if inherited := inheritedMethodParameterType(ctx, parent, methodName, paramIndex, seen); inherited != "" {
			return inherited
		}
	}
	return ""
}

func localTemplateBounds(class *ast.ClassNode, fn *ast.FunctionNode, typeCtx FileTypeContext) map[string]string {
	var bounds map[string]string
	add := func(doc *ast.PHPDocNode) {
		if doc == nil || len(doc.Templates) == 0 {
			return
		}
		if bounds == nil {
			bounds = make(map[string]string, len(doc.Templates))
		}
		for _, template := range doc.Templates {
			bound := normalizeTypeWithContext(template.Bound, typeCtx)
			if !ParseType(bound).IsEmpty() {
				bounds[asciiLowerIdent(template.Name)] = bound
			} else {
				bounds[asciiLowerIdent(template.Name)] = ""
			}
		}
	}
	if class != nil {
		add(class.PHPDoc)
	}
	if fn != nil {
		add(fn.PHPDoc)
	}
	return bounds
}

func buildClassScopeData(class *ast.ClassNode, typeCtx FileTypeContext) classScopeData {
	return buildClassScopeDataWithSeen(nil, class, typeCtx, map[string]struct{}{})
}

func buildClassScopeDataWithContext(ctx *AnalysisContext, class *ast.ClassNode, typeCtx FileTypeContext) classScopeData {
	return buildClassScopeDataWithSeen(ctx, class, typeCtx, map[string]struct{}{})
}

func buildClassScopeDataWithSeen(ctx *AnalysisContext, class *ast.ClassNode, typeCtx FileTypeContext, seen map[string]struct{}) classScopeData {
	data := classScopeData{
		className:               typeCtx.resolveClassLike(class.Name),
		propertyDecls:           make(map[string]Type),
		properties:              make(map[string]Type),
		methods:                 make(map[string]ResolvedMethod),
		methodReturns:           make(map[string]Type),
		propertyCallableReturns: make(map[string]Type),
		propertyArrayShapes:     make(map[string]map[string]arrayShapeField),
		methodArrayShapes:       make(map[string]map[string]arrayShapeField),
	}
	key := asciiLowerIdent(strings.TrimPrefix(data.className, `\`))
	if _, ok := seen[key]; ok {
		return data
	}
	seen[key] = struct{}{}

	if class.Extends != "" {
		parentName := typeCtx.resolveClassLike(class.Extends)
		if parent, ok := typeCtx.ClassNodes[asciiLowerIdent(strings.TrimPrefix(parentName, `\`))]; ok {
			parentData := buildClassScopeDataWithSeen(ctx, parent, typeCtx, seen)
			mergeClassScopeData(&data, parentData)
		}
	}

	classAliases := phpDocTypeAliasBindingsForClass(class, nil, typeCtx, ctx)
	for _, propertyNode := range class.Properties {
		property, ok := propertyNode.(*ast.PropertyNode)
		if !ok {
			continue
		}
		propertyType := TypeFromAST(property.TypeHint, typeCtx)
		if property.PHPDoc != nil && property.PHPDoc.VarType != "" {
			rawVarType := expandPHPDocTypeAliases(property.PHPDoc.VarType, classAliases)
			if len(property.PHPDoc.TypeAliases) > 0 {
				rawVarType = expandPHPDocTypeAliases(rawVarType, phpDocTypeAliasBindings(property.PHPDoc))
			}
			if fields := parseArrayShapeFields(rawVarType, typeCtx); len(fields) > 0 {
				data.propertyArrayShapes[property.Name] = fields
			}
			if callableReturn := callableReturnType(rawVarType, typeCtx); !callableReturn.IsEmpty() {
				propertyType = ParseType("callable")
				data.propertyCallableReturns[property.Name] = callableReturn
			} else {
				propertyTemplates := phpDocTemplateNames(class, nil)
				documented := ParseType(normalizeTemplateAwareType(
					rawVarType,
					typeCtx,
					propertyTemplates,
				))
				documentedTemplate := asciiLowerIdent(strings.TrimSpace(rawVarType))
				_, isBareTemplate := propertyTemplates[documentedTemplate]
				if phpDocRefinesNativeType(documented, propertyType) ||
					phpDocGenericRefinesNativeType(documented, propertyType) ||
					isBareTemplate {
					if !documented.IsEmpty() {
						propertyType = documented
					}
				}
			}
		}
		if !propertyType.IsEmpty() {
			data.propertyDecls[property.Name] = propertyType
			data.properties[property.Name] = propertyType
		}
	}
	for _, promoted := range promotedClassProperties(class, typeCtx) {
		data.propertyDecls[promoted.name] = promoted.typ
		data.properties[promoted.name] = promoted.typ
	}
	for _, methodNode := range class.Methods {
		method, ok := methodNode.(*ast.FunctionNode)
		if !ok {
			continue
		}
		methodType := declaredFunctionReturnTypeInClassWithContext(method, class, typeCtx, ctx)
		conditionalReturn := ""
		if method.PHPDoc != nil {
			if _, conditional := parsePHPDocConditionalType(method.PHPDoc.ReturnType); conditional {
				conditionalReturn = normalizePHPDocConditionalType(
					expandPHPDocTypeAliases(method.PHPDoc.ReturnType, phpDocTypeAliasBindings(class.PHPDoc, method.PHPDoc)),
					typeCtx,
					phpDocTemplateNames(class, method.PHPDoc),
				)
			}
		}
		resolved := ResolvedMethod{
			Name:                  method.Name,
			ReturnType:            methodType.dnfString(),
			ConditionalReturnType: conditionalReturn,
			CallableReturnType:    callableReturnType(methodReturnTypeAnnotation(method), typeCtx).dnfString(),
			Params:                make([]ResolvedParam, 0, len(method.Params)),
		}
		for _, paramNode := range method.Params {
			param, ok := paramNode.(*ast.ParamNode)
			if !ok {
				continue
			}
			paramType := TypeFromAST(param.TypeHint, typeCtx)
			if paramType.IsEmpty() && method.PHPDoc != nil {
				documented := expandPHPDocTypeAliases(method.PHPDoc.GetParamTypeFromPHPDoc(param.Name), phpDocTypeAliasBindings(class.PHPDoc, method.PHPDoc))
				paramType = ParseType(normalizeTypeWithContext(documented, typeCtx))
			}
			resolved.Params = append(resolved.Params, ResolvedParam{
				Name:       param.Name,
				Type:       paramType.dnfString(),
				HasDefault: param.DefaultValue != nil,
				IsVariadic: param.IsVariadic,
				IsByRef:    param.IsByRef,
				IsOut:      param.IsByRef,
			})
		}
		data.methods[asciiLowerIdent(method.Name)] = resolved
		if !methodType.IsEmpty() {
			data.methodReturns[asciiLowerIdent(method.Name)] = methodType
		}
		if fields := parseArrayShapeFields(methodReturnTypeAnnotation(method), typeCtx); len(fields) > 0 {
			data.methodArrayShapes[asciiLowerIdent(method.Name)] = fields
		}
	}
	return data
}

func mergeClassScopeData(dst *classScopeData, src classScopeData) {
	for name, typ := range src.propertyDecls {
		dst.propertyDecls[name] = typ
	}
	for name, typ := range src.properties {
		dst.properties[name] = typ
	}
	for name, method := range src.methods {
		dst.methods[name] = method
	}
	for name, typ := range src.methodReturns {
		dst.methodReturns[name] = typ
	}
	for name, typ := range src.propertyCallableReturns {
		dst.propertyCallableReturns[name] = typ
	}
	for name, fields := range src.propertyArrayShapes {
		dst.propertyArrayShapes[name] = fields
	}
	for name, fields := range src.methodArrayShapes {
		dst.methodArrayShapes[name] = fields
	}
}

func copyTypeMap(src map[string]Type) map[string]Type {
	dst := make(map[string]Type, len(src))
	for name, typ := range src {
		dst[name] = typ
	}
	return dst
}

func copyGenericContext(src map[string]GenericInstance) map[string]GenericInstance {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]GenericInstance, len(src))
	for name, inst := range src {
		dst[name] = inst
	}
	return dst
}

func copyArrayShapeCallables(src map[string]map[string]arrayShapeField) map[string]map[string]arrayShapeField {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]map[string]arrayShapeField, len(src))
	for name, fields := range src {
		dst[name] = fields
	}
	return dst
}

func arrayShapeFieldsOf(expr ast.Node, scope *functionScope, ctx *AnalysisContext) map[string]arrayShapeField {
	if expr == nil || scope == nil {
		return nil
	}
	switch node := expr.(type) {
	case *ast.VariableNode:
		return scope.arrayShapeCallables[node.Name]
	case *ast.ArrayAccessNode:
		return lookupArrayShapeField(arrayShapeFieldsOf(node.Var, scope, ctx), node.Index, scope).nested
	case *ast.PropertyFetchNode:
		return propertyArrayShapesOf(node, scope, ctx)
	case *ast.MethodCallNode:
		return methodArrayShapesOf(node, scope, ctx)
	case *ast.ClassConstFetchNode:
		return staticPropertyArrayShapesOf(node, scope, ctx)
	default:
		return nil
	}
}

func inferArrayShapeCallableReturn(node *ast.ArrayAccessNode, scope *functionScope, ctx *AnalysisContext) Type {
	if node == nil {
		return EmptyType()
	}
	return lookupArrayShapeField(arrayShapeFieldsOf(node.Var, scope, ctx), node.Index, scope).callable
}

func propertyArrayShapesOf(node *ast.PropertyFetchNode, scope *functionScope, ctx *AnalysisContext) map[string]arrayShapeField {
	if node == nil || scope == nil {
		return nil
	}
	if object, ok := node.Object.(*ast.VariableNode); ok && object.Name == "this" {
		return scope.propertyArrayShapes[node.Property]
	}
	objectType := inferType(node.Object, scope, ctx)
	className, ok := objectType.SingleClassName()
	if !ok {
		return nil
	}
	if strings.EqualFold(className, scope.className) {
		return scope.propertyArrayShapes[node.Property]
	}
	data, ok := analysisClassScopeDataByName(ctx, className, scope.typeCtx)
	if !ok {
		return nil
	}
	return data.propertyArrayShapes[node.Property]
}

func methodArrayShapesOf(node *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext) map[string]arrayShapeField {
	if node == nil || scope == nil {
		return nil
	}
	key := asciiLowerIdent(node.Method)
	if object, ok := node.Object.(*ast.VariableNode); ok && object.Name == "this" {
		return scope.methodArrayShapes[key]
	}
	objectType := inferType(node.Object, scope, ctx)
	className, ok := objectType.SingleClassName()
	if !ok {
		return nil
	}
	if strings.EqualFold(className, scope.className) {
		return scope.methodArrayShapes[key]
	}
	data, ok := analysisClassScopeDataByName(ctx, className, scope.typeCtx)
	if !ok {
		return nil
	}
	return data.methodArrayShapes[key]
}

func staticPropertyArrayShapesOf(node *ast.ClassConstFetchNode, scope *functionScope, ctx *AnalysisContext) map[string]arrayShapeField {
	if node == nil || scope == nil || node.ConstExpr != nil || !strings.HasPrefix(node.Const, "$") {
		return nil
	}
	property := strings.TrimPrefix(node.Const, "$")
	className := strings.TrimLeft(node.Class, "\\")
	if className == "" || strings.EqualFold(className, "self") || strings.EqualFold(className, "static") {
		return scope.propertyArrayShapes[property]
	}
	data, ok := analysisClassScopeDataByName(ctx, className, scope.typeCtx)
	if !ok {
		return nil
	}
	return data.propertyArrayShapes[property]
}

type arrayIndexLookup struct {
	keys    []string
	all     bool
	numeric bool
}

func (lookup arrayIndexLookup) empty() bool {
	return !lookup.all && !lookup.numeric && len(lookup.keys) == 0
}

func lookupArrayShapeField(fields map[string]arrayShapeField, index ast.Node, scope *functionScope) arrayShapeField {
	if len(fields) == 0 {
		return arrayShapeField{}
	}
	lookup := resolveArrayIndex(index, scope)
	if lookup.empty() {
		return arrayShapeField{}
	}
	var result arrayShapeField
	for key, field := range fields {
		if !arrayIndexIncludes(lookup, key) {
			continue
		}
		result = mergeArrayShapeField(result, field)
	}
	return result
}

func arrayIndexIncludes(lookup arrayIndexLookup, key string) bool {
	if lookup.all {
		return true
	}
	if lookup.numeric {
		return isNumericArrayKey(key)
	}
	for _, candidate := range lookup.keys {
		if candidate == key {
			return true
		}
	}
	return false
}

func mergeArrayShapeField(left, right arrayShapeField) arrayShapeField {
	if left.empty() {
		return right
	}
	if right.empty() {
		return left
	}
	nested := copyArrayShapeFieldMap(left.nested)
	for key, field := range right.nested {
		if nested == nil {
			nested = make(map[string]arrayShapeField)
		}
		nested[key] = mergeArrayShapeField(nested[key], field)
	}
	return arrayShapeField{
		callable:         unionInferredTypes(left.callable, right.callable),
		nested:           nested,
		typ:              unionInferredTypes(left.typ, right.typ),
		stringRefinement: mergeStringRefinement(left.stringRefinement, right.stringRefinement),
	}
}

func mergeStringRefinement(left, right string) string {
	if left == right {
		return left
	}
	return ""
}

func copyArrayShapeFieldMap(src map[string]arrayShapeField) map[string]arrayShapeField {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]arrayShapeField, len(src))
	for key, field := range src {
		dst[key] = field
	}
	return dst
}

func resolveArrayIndex(node ast.Node, scope *functionScope) arrayIndexLookup {
	if node == nil {
		return arrayIndexLookup{}
	}
	if key, ok := literalArrayKey(node); ok {
		return arrayIndexLookup{keys: []string{key}}
	}
	switch value := node.(type) {
	case *ast.ConcatNode:
		parts := make([]string, 0, len(value.Parts))
		for _, part := range value.Parts {
			partLookup := resolveArrayIndex(part, scope)
			if partLookup.all || partLookup.numeric || len(partLookup.keys) != 1 {
				return arrayIndexLookup{}
			}
			parts = append(parts, partLookup.keys[0])
		}
		if len(parts) == 0 {
			return arrayIndexLookup{}
		}
		return arrayIndexLookup{keys: []string{strings.Join(parts, "")}}
	case *ast.BinaryExpr:
		if value.Operator == "." {
			return resolveArrayIndex(&ast.ConcatNode{Parts: []ast.Node{value.Left, value.Right}}, scope)
		}
	case *ast.TernaryExpr:
		ifTrue := value.IfTrue
		if ifTrue == nil {
			ifTrue = value.Condition
		}
		return mergeArrayIndexLookups(resolveArrayIndex(ifTrue, scope), resolveArrayIndex(value.IfFalse, scope))
	case *ast.MatchNode:
		if len(value.Arms) == 0 {
			return arrayIndexLookup{}
		}
		lookup := resolveArrayIndex(value.Arms[0].Body, scope)
		for _, arm := range value.Arms[1:] {
			lookup = mergeArrayIndexLookups(lookup, resolveArrayIndex(arm.Body, scope))
		}
		return lookup
	case *ast.IdentifierNode:
		if scope != nil {
			if key, ok := scope.typeCtx.Constants[value.Value]; ok {
				return arrayIndexLookup{keys: []string{key}}
			}
		}
		return arrayIndexLookup{}
	case *ast.VariableNode:
		if scope != nil {
			if keys := scope.arrayIndexKeys[value.Name]; len(keys) > 0 {
				return arrayIndexLookup{keys: append([]string(nil), keys...)}
			}
			if typ, ok := scope.variable(value.Name); ok {
				return arrayIndexLookupFromType(typ)
			}
		}
		return arrayIndexLookup{}
	case *ast.ClassConstFetchNode:
		if key, ok := classConstantArrayKey(value, scope); ok {
			return arrayIndexLookup{keys: []string{key}}
		}
	}
	return arrayIndexLookup{}
}

func mergeArrayIndexLookups(left, right arrayIndexLookup) arrayIndexLookup {
	if left.empty() && right.empty() {
		return arrayIndexLookup{}
	}
	if left.all || right.all || left.empty() || right.empty() {
		return arrayIndexLookup{all: true}
	}
	if left.numeric && right.numeric {
		return arrayIndexLookup{numeric: true}
	}
	if left.numeric || right.numeric {
		return arrayIndexLookup{all: true}
	}
	return arrayIndexLookup{keys: uniqueStrings(append(append([]string{}, left.keys...), right.keys...))}
}

func arrayIndexLookupFromType(typ Type) arrayIndexLookup {
	if typ.IsEmpty() {
		return arrayIndexLookup{}
	}
	if typ.hasBuiltin("mixed") || typ.hasBuiltin("string") {
		return arrayIndexLookup{all: true}
	}
	if typ.hasBuiltin("int") || typ.hasBuiltin("float") {
		return arrayIndexLookup{numeric: true}
	}
	return arrayIndexLookup{}
}

func classConstantArrayKey(node *ast.ClassConstFetchNode, scope *functionScope) (string, bool) {
	if node == nil || node.ConstExpr != nil || node.Const == "" || strings.HasPrefix(node.Const, "$") || scope == nil {
		return "", false
	}
	values := classConstantValuesFor(node.Class, scope)
	key, ok := values[node.Const]
	return key, ok
}

func classConstantValuesFor(className string, scope *functionScope) map[string]string {
	if scope == nil {
		return nil
	}
	className = strings.TrimLeft(className, "\\")
	if className == "" || strings.EqualFold(className, "self") || strings.EqualFold(className, "static") || (scope.className != "" && strings.EqualFold(className, scope.className)) {
		return scope.classConstantValues
	}
	class, ok := scope.typeCtx.ClassNodes[asciiLowerIdent(className)]
	if !ok {
		return nil
	}
	return classConstantLiteralValues(class)
}

func classConstantLiteralValues(class *ast.ClassNode) map[string]string {
	if class == nil {
		return nil
	}
	values := make(map[string]string)
	var visit func(ast.Node)
	visit = func(node ast.Node) {
		switch value := node.(type) {
		case *ast.ConstantNode:
			if key, ok := literalArrayKey(value.Value); ok {
				values[value.Name] = key
			}
		case *ast.BlockNode:
			for _, child := range value.Statements {
				visit(child)
			}
		}
	}
	for _, node := range class.Constants {
		visit(node)
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

func isNumericArrayKey(key string) bool {
	_, err := strconv.ParseInt(key, 10, 64)
	return err == nil
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func copyArrayIndexKeys(src map[string][]string) map[string][]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string][]string, len(src))
	for name, keys := range src {
		dst[name] = keys
	}
	return dst
}

func literalArrayKey(node ast.Node) (string, bool) {
	switch value := node.(type) {
	case *ast.StringNode:
		return value.Value, true
	case *ast.StringLiteral:
		return value.Value, true
	case *ast.IntegerNode:
		return strconv.FormatInt(value.Value, 10), true
	case *ast.IntegerLiteral:
		return strconv.FormatInt(value.Value, 10), true
	default:
		return "", false
	}
}

type promotedProperty struct {
	name string
	typ  Type
}

func promotedClassProperties(class *ast.ClassNode, typeCtx FileTypeContext) []promotedProperty {
	if class == nil {
		return nil
	}

	var properties []promotedProperty
	for _, methodNode := range class.Methods {
		method, ok := methodNode.(*ast.FunctionNode)
		if !ok || method == nil || !strings.EqualFold(method.Name, "__construct") {
			continue
		}
		for _, paramNode := range method.Params {
			param, ok := paramNode.(*ast.ParamNode)
			if !ok || !param.IsPromoted {
				continue
			}
			paramType := TypeFromAST(param.TypeHint, typeCtx)
			if method.PHPDoc != nil {
				documented := expandPHPDocTypeAliases(method.PHPDoc.GetParamTypeFromPHPDoc(param.Name), phpDocTypeAliasBindings(class.PHPDoc, method.PHPDoc))
				if documented != "" {
					templates := phpDocTemplateNames(class, method.PHPDoc)
					documentedType := ParseType(normalizeTemplateAwareType(documented, typeCtx, templates))
					documentedTemplate := asciiLowerIdent(strings.TrimSpace(documented))
					_, isBareTemplate := templates[documentedTemplate]
					if paramType.IsEmpty() || isBareTemplate || promotedPHPDocRefinesNativeType(documentedType, paramType) {
						paramType = documentedType
					}
				}
			}
			if paramType.IsEmpty() {
				continue
			}
			properties = append(properties, promotedProperty{name: param.Name, typ: paramType})
		}
	}
	return properties
}

func phpDocRefinesNativeType(documented, native Type) bool {
	return native.IsEmpty() || documented.hasMockObjectType() || documented.hasIntersectionAlternative() || documented.hasOnlyBuiltinAtoms() && native.Accepts(documented)
}

func (s *functionScope) clone() *functionScope {
	if s == nil {
		return nil
	}
	s.variablesOwned = false
	s.propertiesOwned = false
	s.callablesShared = true
	s.arrayShapesShared = true
	s.arrayIndexKeysShared = true
	s.genericContextShared = true
	clone := &functionScope{
		functionScopeContext:   s.functionScopeContext,
		variables:              s.variables,
		properties:             s.properties,
		variablesOwned:         false,
		propertiesOwned:        false,
		callableInferenceDepth: s.callableInferenceDepth,
		callableSignatures:     s.callableSignatures,
		callablesShared:        true,
		arrayShapeCallables:    s.arrayShapeCallables,
		arrayShapesShared:      true,
		arrayIndexKeys:         s.arrayIndexKeys,
		arrayIndexKeysShared:   true,
		genericContext:         s.genericContext,
		genericContextShared:   true,
	}
	return clone
}

func copyProvidedMethods(src map[string]map[string]struct{}) map[string]map[string]struct{} {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]map[string]struct{}, len(src))
	for name, methods := range src {
		dst[name] = methods
	}
	return dst
}

func (s *functionScope) provideMethod(variable, method string) {
	if s == nil || s.functionScopeContext == nil || variable == "" || method == "" {
		return
	}
	key := asciiLowerIdent(method)
	if existing, ok := s.providedMethods[variable]; ok {
		if _, found := existing[key]; found {
			return
		}
	}
	copied := *s.functionScopeContext
	copied.providedMethods = copyProvidedMethods(s.providedMethods)
	if copied.providedMethods == nil {
		copied.providedMethods = make(map[string]map[string]struct{})
	}
	methods := copied.providedMethods[variable]
	next := make(map[string]struct{}, len(methods)+1)
	for name := range methods {
		next[name] = struct{}{}
	}
	next[key] = struct{}{}
	copied.providedMethods[variable] = next
	s.functionScopeContext = &copied
}

func (s *functionScope) hasProvidedMethod(variable, method string) bool {
	if s == nil || s.functionScopeContext == nil || variable == "" || method == "" {
		return false
	}
	methods, ok := s.providedMethods[variable]
	if !ok {
		return false
	}
	_, ok = methods[asciiLowerIdent(method)]
	return ok
}

func copyTruthyGuards(src map[string]ast.Node) map[string]ast.Node {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]ast.Node, len(src))
	for name, expr := range src {
		dst[name] = expr
	}
	return dst
}

func copyExceptionSources(src map[string]*ast.NewNode) map[string]*ast.NewNode {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]*ast.NewNode, len(src))
	for name, node := range src {
		dst[name] = node
	}
	return dst
}

func (s *functionScope) setTruthyGuard(variable string, condition ast.Node) {
	if s == nil || s.functionScopeContext == nil || variable == "" || condition == nil {
		return
	}
	copied := *s.functionScopeContext
	copied.truthyGuards = copyTruthyGuards(s.truthyGuards)
	if copied.truthyGuards == nil {
		copied.truthyGuards = make(map[string]ast.Node)
	}
	copied.truthyGuards[variable] = condition
	s.functionScopeContext = &copied
}

func (s *functionScope) truthyGuard(variable string) ast.Node {
	if s == nil || s.functionScopeContext == nil || variable == "" {
		return nil
	}
	return s.truthyGuards[variable]
}

func (s *functionScope) setExceptionSource(variable string, node *ast.NewNode) {
	if s == nil || s.functionScopeContext == nil || variable == "" || node == nil {
		return
	}
	copied := *s.functionScopeContext
	copied.exceptionSources = copyExceptionSources(s.exceptionSources)
	if copied.exceptionSources == nil {
		copied.exceptionSources = make(map[string]*ast.NewNode)
	}
	copied.exceptionSources[variable] = node
	s.functionScopeContext = &copied
}

func (s *functionScope) exceptionSource(variable string) *ast.NewNode {
	if s == nil || s.functionScopeContext == nil || variable == "" {
		return nil
	}
	return s.exceptionSources[variable]
}

func (s *functionScope) setCallableReturn(name string, typ Type) {
	if s == nil || name == "" || typ.IsEmpty() {
		return
	}
	s.makeCallableSignaturesOwned()
	signature := s.callableSignatures[name]
	signature.returnType = typ
	s.callableSignatures[name] = signature
}

func (s *functionScope) clearCallableReturn(name string) {
	if s == nil || s.callableSignatures == nil {
		return
	}
	signature, exists := s.callableSignatures[name]
	if !exists || signature.returnType.IsEmpty() {
		return
	}
	s.makeCallableSignaturesOwned()
	signature.returnType = EmptyType()
	if len(signature.params) == 0 {
		delete(s.callableSignatures, name)
	} else {
		s.callableSignatures[name] = signature
	}
}

func (s *functionScope) setCallableParams(name string, params []ResolvedParam) {
	if s == nil || name == "" || len(params) == 0 {
		return
	}
	s.makeCallableSignaturesOwned()
	signature := s.callableSignatures[name]
	signature.params = append([]ResolvedParam(nil), params...)
	s.callableSignatures[name] = signature
}

func (s *functionScope) clearCallableParams(name string) {
	if s == nil || s.callableSignatures == nil {
		return
	}
	signature, exists := s.callableSignatures[name]
	if !exists || len(signature.params) == 0 {
		return
	}
	s.makeCallableSignaturesOwned()
	signature.params = nil
	if signature.returnType.IsEmpty() {
		delete(s.callableSignatures, name)
	} else {
		s.callableSignatures[name] = signature
	}
}

func (s *functionScope) makeCallableSignaturesOwned() {
	if s.callablesShared {
		s.callableSignatures = copyCallableSignatures(s.callableSignatures)
		s.callablesShared = false
	}
	if s.callableSignatures == nil {
		s.callableSignatures = make(map[string]callableSignature)
	}
}

func copyCallableSignatures(src map[string]callableSignature) map[string]callableSignature {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]callableSignature, len(src))
	for name, signature := range src {
		signature.params = append([]ResolvedParam(nil), signature.params...)
		dst[name] = signature
	}
	return dst
}

func (s *functionScope) setArrayShapeCallables(name string, fields map[string]arrayShapeField) {
	if s == nil || name == "" || len(fields) == 0 {
		return
	}
	if s.arrayShapesShared {
		s.arrayShapeCallables = copyArrayShapeCallables(s.arrayShapeCallables)
		s.arrayShapesShared = false
	}
	if s.arrayShapeCallables == nil {
		s.arrayShapeCallables = make(map[string]map[string]arrayShapeField)
	}
	s.arrayShapeCallables[name] = fields
}

func (s *functionScope) clearArrayShapeCallables(name string) {
	if s == nil || s.arrayShapeCallables == nil {
		return
	}
	if _, exists := s.arrayShapeCallables[name]; !exists {
		return
	}
	if s.arrayShapesShared {
		s.arrayShapeCallables = copyArrayShapeCallables(s.arrayShapeCallables)
		s.arrayShapesShared = false
	}
	delete(s.arrayShapeCallables, name)
}

func (s *functionScope) setArrayIndexKeys(name string, keys []string) {
	if s == nil || name == "" || len(keys) == 0 {
		return
	}
	if s.arrayIndexKeysShared {
		s.arrayIndexKeys = copyArrayIndexKeys(s.arrayIndexKeys)
		s.arrayIndexKeysShared = false
	}
	if s.arrayIndexKeys == nil {
		s.arrayIndexKeys = make(map[string][]string)
	}
	s.arrayIndexKeys[name] = append([]string(nil), keys...)
}

func (s *functionScope) clearArrayIndexKeys(name string) {
	if s == nil || s.arrayIndexKeys == nil {
		return
	}
	if _, exists := s.arrayIndexKeys[name]; !exists {
		return
	}
	if s.arrayIndexKeysShared {
		s.arrayIndexKeys = copyArrayIndexKeys(s.arrayIndexKeys)
		s.arrayIndexKeysShared = false
	}
	delete(s.arrayIndexKeys, name)
}

func (s *functionScope) setGenericContext(name string, instance GenericInstance) {
	if s == nil || name == "" {
		return
	}
	if s.genericContextShared {
		s.genericContext = copyGenericContext(s.genericContext)
		s.genericContextShared = false
	}
	if s.genericContext == nil {
		s.genericContext = make(map[string]GenericInstance)
	}
	instance.TypeArguments = append([]string(nil), instance.TypeArguments...)
	s.genericContext[name] = instance
}

func (s *functionScope) clearGenericContext(name string) {
	if s == nil || s.genericContext == nil {
		return
	}
	if _, exists := s.genericContext[name]; !exists {
		return
	}
	if s.genericContextShared {
		s.genericContext = copyGenericContext(s.genericContext)
		s.genericContextShared = false
	}
	delete(s.genericContext, name)
}

func definiteArrayIndexKeys(expr ast.Node, scope *functionScope) []string {
	lookup := resolveArrayIndex(expr, scope)
	if lookup.all || lookup.numeric || len(lookup.keys) == 0 {
		return nil
	}
	return lookup.keys
}

func (s *functionScope) setVariable(name string, typ Type) {
	if s == nil {
		return
	}
	if s.variables == nil {
		s.variables = rootScopeTypeLayer(nil)
		s.variablesOwned = true
	} else if !s.variablesOwned {
		s.variables = deltaScopeTypeLayer(s.variables)
		s.variablesOwned = true
	}
	s.variables.set(name, typ)
}

func (s *functionScope) setProperty(name string, typ Type) {
	if s == nil {
		return
	}
	if s.properties == nil {
		s.properties = rootScopeTypeLayer(nil)
		s.propertiesOwned = true
	} else if !s.propertiesOwned {
		s.properties = deltaScopeTypeLayer(s.properties)
		s.propertiesOwned = true
	}
	s.properties.set(name, typ)
}

func (s *functionScope) variable(name string) (Type, bool) {
	if s == nil {
		return EmptyType(), false
	}
	return s.variables.get(name)
}

func (s *functionScope) property(name string) (Type, bool) {
	if s == nil {
		return EmptyType(), false
	}
	return s.properties.get(name)
}

func applyExpressionScope(scope *functionScope, expr ast.Node, ctx *AnalysisContext) {
	if condition, ok := assertionCondition(expr); ok {
		applyConditionTrueScope(scope, condition, ctx)
		return
	}
	applyPHPUnitAssertionScope(scope, expr, ctx)
	assignment, ok := expr.(*ast.AssignmentNode)
	if !ok {
		return
	}
	applyAssignmentScope(scope, assignment, ctx)
}

func assignmentExpr(expr ast.Node) *ast.AssignmentNode {
	assignment, _ := expr.(*ast.AssignmentNode)
	return assignment
}

func varDocOverridesAssignment(doc *ast.PHPDocNode, assignment *ast.AssignmentNode) bool {
	if doc == nil || strings.TrimSpace(doc.VarType) == "" || assignment == nil {
		return false
	}
	left, ok := assignment.Left.(*ast.VariableNode)
	if !ok {
		return false
	}
	name := strings.TrimSpace(doc.VarName)
	return name == "" || name == left.Name
}

func applyExpressionStmtVarDocBefore(scope *functionScope, stmt *ast.ExpressionStmt) {
	if stmt == nil {
		return
	}
	assignment := assignmentExpr(stmt.Expr)
	if varDocOverridesAssignment(stmt.PHPDoc, assignment) {
		return
	}
	applyVarDocScope(scope, stmt.PHPDoc, assignment)
}

func applyExpressionStmtScope(scope *functionScope, stmt *ast.ExpressionStmt, ctx *AnalysisContext) {
	if stmt == nil {
		return
	}
	applyExpressionScope(scope, stmt.Expr, ctx)
	assignment := assignmentExpr(stmt.Expr)
	if varDocOverridesAssignment(stmt.PHPDoc, assignment) {
		applyVarDocScope(scope, stmt.PHPDoc, assignment)
	}
}

func applyVarDocScope(scope *functionScope, doc *ast.PHPDocNode, assignment *ast.AssignmentNode) {
	if scope == nil || doc == nil {
		return
	}
	raw := strings.TrimSpace(doc.VarType)
	if raw == "" {
		return
	}
	name := strings.TrimSpace(doc.VarName)
	if name == "" {
		if assignment == nil {
			return
		}
		left, ok := assignment.Left.(*ast.VariableNode)
		if !ok {
			return
		}
		name = left.Name
	}
	raw = expandPHPDocTypeAliases(raw, scope.typeAliases)
	templates := scopeTemplateNames(scope)
	normalized := normalizeTypeWithContext(raw, scope.typeCtx)
	bareTemplate := strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	if isKnownTemplateName(bareTemplate, templates) || isTemplateOnlyUnionType(raw, templates) {
		normalized = normalizeTemplateAwareType(raw, scope.typeCtx, templates)
	}
	typ := ParseType(normalized)
	if typ.IsEmpty() {
		return
	}
	scope.clearCallableReturn(name)
	scope.clearCallableParams(name)
	scope.clearArrayShapeCallables(name)
	scope.clearArrayIndexKeys(name)
	scope.clearGenericContext(name)
	scope.setVariable(name, typ)
	if genInst, ok := parseGenericTypeFromString(normalized); ok {
		scope.setGenericContext(name, genInst)
	} else if genInst, ok := parseGenericTypeFromString(raw); ok {
		scope.setGenericContext(name, genInst)
	}
	if fields := parseArrayShapeFields(raw, scope.typeCtx); len(fields) > 0 {
		scope.setArrayShapeCallables(name, fields)
	}
	if returnType := callableReturnType(raw, scope.typeCtx); !returnType.IsEmpty() {
		scope.setCallableReturn(name, returnType)
	}
	if params := resolvedCallableParamTypes(raw, scope.typeCtx, nil); len(params) > 0 {
		scope.setCallableParams(name, params)
	}
}

func isTemplateOnlyUnionType(raw string, templates map[string]struct{}) bool {
	parts := splitTopLevelTypesMulti(strings.TrimSpace(raw), '|')
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || strings.ContainsAny(part, `&<>()`) {
			return false
		}
		if isKnownTemplateName(strings.TrimPrefix(part, "?"), templates) {
			continue
		}
		if atom, ok := normalizeTypeAtom(strings.TrimPrefix(part, "?")); !ok || atom.kind != typeKindBuiltin {
			return false
		}
	}
	return true
}

func assertionCondition(expr ast.Node) (ast.Node, bool) {
	call, ok := expr.(*ast.FunctionCallNode)
	if !ok || len(call.Args) == 0 {
		return nil, false
	}
	nameNode, ok := call.Name.(*ast.IdentifierNode)
	if !ok {
		return nil, false
	}
	name := strings.TrimLeft(nameNode.Value, "\\")
	if idx := strings.LastIndex(name, "\\"); idx != -1 {
		name = name[idx+1:]
	}
	if !strings.EqualFold(name, "assert") {
		return nil, false
	}
	return argumentValue(call.Args[0]), true
}

func applyAssignmentScope(scope *functionScope, assignment *ast.AssignmentNode, ctx *AnalysisContext) {
	if scope == nil || assignment == nil {
		return
	}

	assignedType := inferType(assignment.Right, scope, ctx)
	if assignment.Operator == ".=" {
		assignedType = inferType(&ast.ConcatNode{Parts: []ast.Node{assignment.Left, assignment.Right}}, scope, ctx)
	}
	if refined := refineLiteralAssignmentType(assignment.Right, assignedType); !refined.IsEmpty() {
		assignedType = refined
	}
	switch left := assignment.Left.(type) {
	case *ast.VariableNode:
		signature, signatureKnown := inferCallableExpressionSignature(assignment.Right, scope, ctx)
		scope.clearCallableReturn(left.Name)
		scope.clearCallableParams(left.Name)
		scope.clearArrayShapeCallables(left.Name)
		scope.clearArrayIndexKeys(left.Name)
		scope.clearGenericContext(left.Name)
		scope.setVariable(left.Name, assignedType)
		if keys := definiteArrayIndexKeys(assignment.Right, scope); len(keys) > 0 {
			scope.setArrayIndexKeys(left.Name, keys)
		}
		if signatureKnown {
			scope.setCallableReturn(left.Name, signature.returnType)
			scope.setCallableParams(left.Name, signature.params)
		} else if returnType := inferCallableInvocationReturn(assignment.Right, scope, ctx); !returnType.IsEmpty() {
			scope.setCallableReturn(left.Name, returnType)
		}
		if source, ok := assignment.Right.(*ast.VariableNode); ok {
			if fields := scope.arrayShapeCallables[source.Name]; len(fields) > 0 {
				scope.setArrayShapeCallables(left.Name, fields)
			}
		}
		if nested := arrayShapeFieldsOf(assignment.Right, scope, ctx); len(nested) > 0 {
			scope.setArrayShapeCallables(left.Name, nested)
		}
		// If the assigned type contains generic arguments, track it
		if genInst, ok := parseGenericTypeFromString(assignedType.String()); ok {
			scope.setGenericContext(left.Name, genInst)
		}
		if conditionIsAndChain(assignment.Right) {
			scope.setTruthyGuard(left.Name, assignment.Right)
		}
		if constructed, ok := assignment.Right.(*ast.NewNode); ok {
			scope.setExceptionSource(left.Name, constructed)
		}
	case *ast.PropertyFetchNode:
		if object, ok := left.Object.(*ast.VariableNode); ok && object.Name == "this" {
			scope.setProperty(left.Property, assignedType)
		}
	}
}

func inferNewType(node *ast.NewNode) Type {
	return inferNewTypeWithScope(node, nil)
}

func inferNewTypeWithScope(node *ast.NewNode, scope *functionScope) Type {
	if node == nil {
		return MixedType()
	}
	className := node.ClassName
	if strings.HasPrefix(className, "$") {
		if target, ok := classStringTarget(scope, strings.TrimPrefix(className, "$")); ok {
			return target
		}
		return MixedType()
	}
	if className == "" {
		if variable, ok := node.ClassExpr.(*ast.VariableNode); ok {
			if target, found := classStringTarget(scope, variable.Name); found {
				return target
			}
			return MixedType()
		}
		if ident, ok := node.ClassExpr.(*ast.IdentifierNode); ok {
			className = ident.Value
		}
	}
	if className == "" {
		return MixedType()
	}
	if scope != nil {
		className = scope.typeCtx.resolveClassLike(className)
	}
	return ClassType(className)
}

func classStringTarget(scope *functionScope, variable string) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	instance, ok := scope.genericContext[variable]
	if !ok || !strings.EqualFold(instance.ClassName, "class-string") || len(instance.TypeArguments) != 1 {
		return EmptyType(), false
	}
	target := ParseType(instance.TypeArguments[0])
	_, single := target.SingleClassName()
	return target, single
}

func declaredCallableExpressionReturnType(expr ast.Node, typeCtx FileTypeContext) Type {
	switch closure := expr.(type) {
	case *ast.FunctionNode:
		return declaredFunctionReturnType(closure, typeCtx)
	case *ast.ArrowFunctionNode:
		if closure.ReturnType == nil {
			return EmptyType()
		}
		return TypeFromAST(closure.ReturnType, typeCtx)
	default:
		return EmptyType()
	}
}

func inferClassConstFetchType(node *ast.ClassConstFetchNode, scope *functionScope, ctx *AnalysisContext) Type {
	if node == nil {
		return MixedType()
	}
	if node.Const == "class" {
		return ParseType("string")
	}
	var typeCtx FileTypeContext
	currentName := ""
	if scope != nil {
		typeCtx = scope.typeCtx
		currentName = scope.className
	}
	className := typeCtx.resolveClassLike(node.Class)
	switch asciiLowerIdent(strings.TrimPrefix(node.Class, `\`)) {
	case "self", "static":
		className = currentName
	}
	if ctx == nil || ctx.Resolver == nil || className == "" || isSpecialClassName(className) {
		return MixedType()
	}
	if class, ok := resolveClassView(ctx.Resolver, className); ok && class.Kind == "enum" {
		if _, ok := ctx.Resolver.ResolveConstant(class.Name, node.Const); ok {
			return ParseType(class.Name)
		}
	}
	if constant, ok := ctx.Resolver.ResolveConstant(className, node.Const); ok && strings.TrimSpace(constant.Type) != "" {
		return ParseType(constant.Type)
	}
	return MixedType()
}

func inferPropertyFetchType(node *ast.PropertyFetchNode, scope *functionScope, ctx *AnalysisContext) Type {
	if node == nil {
		return MixedType()
	}
	if object, ok := node.Object.(*ast.VariableNode); ok && object.Name == "this" && scope != nil {
		// Narrowed/assigned type takes precedence over the declared type so
		// that flow-based updates (e.g. lazy-init null strips) are respected.
		if propertyType, ok := scope.property(node.Property); ok {
			return propertyType
		}
		if propertyType, ok := resolveSameClassPropertyType(scope, node.Property); ok {
			return propertyType
		}
		if ctx != nil && ctx.Resolver != nil && scope.className != "" {
			if property, ok := ctx.Resolver.ResolveProperty(scope.className, node.Property); ok {
				return ParseType(expandResolvedClassTypeAliases(ctx.Resolver, property.DeclaringClass, property.Type))
			}
		}
	}
	if object, ok := node.Object.(*ast.VariableNode); ok && object.Name != "this" && scope != nil {
		if key, ok := foreignPropertyKey(node); ok {
			if propertyType, ok := scope.property(key); ok {
				return propertyType
			}
		}
	}

	objectType := inferType(node.Object, scope, ctx)
	className, ok := objectType.SingleClassName()
	if !ok {
		return MixedType()
	}
	if scope != nil && strings.EqualFold(className, scope.className) {
		// The receiver is not $this: its declaration is shared, its value is not.
		if propertyType, ok := resolveSameClassPropertyType(scope, node.Property); ok {
			return propertyType
		}
	}
	if ctx != nil && ctx.Resolver != nil {
		if property, ok := ctx.Resolver.ResolveProperty(className, node.Property); ok {
			return ParseType(expandResolvedClassTypeAliases(ctx.Resolver, property.DeclaringClass, property.Type))
		}
	}
	return MixedType()
}

func inferBackedEnumCaseValueType(expr ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	property, ok := expr.(*ast.PropertyFetchNode)
	if !ok || property.Property != "value" || scope == nil || ctx == nil || ctx.Resolver == nil {
		return EmptyType()
	}
	enumCase, ok := property.Object.(*ast.ClassConstFetchNode)
	if !ok || enumCase.Const == "class" {
		return EmptyType()
	}
	className := scope.typeCtx.resolveClassLike(enumCase.Class)
	switch asciiLowerIdent(strings.TrimPrefix(enumCase.Class, `\`)) {
	case "self", "static":
		className = scope.className
	}
	if className == "" {
		return EmptyType()
	}
	class, ok := resolveClassView(ctx.Resolver, className)
	if !ok || class.Kind != "enum" {
		return EmptyType()
	}
	constant, ok := ctx.Resolver.ResolveConstant(className, enumCase.Const)
	if !ok || constant.ValueType == "" {
		return EmptyType()
	}
	return ParseType(constant.ValueType)
}

func inferredMethodReturnType(method ResolvedMethod, calleeClass string, ctx *AnalysisContext) Type {
	return inferredMethodReturnTypeWithBindings(method, calleeClass, ctx, nil)
}

func inferredMethodReturnTypeWithBindings(method ResolvedMethod, calleeClass string, ctx *AnalysisContext, bindings map[string]string) Type {
	return inferredMethodReturnTypePreserving(method, calleeClass, ctx, bindings, nil)
}

func inferredMethodReturnTypePreserving(method ResolvedMethod, calleeClass string, ctx *AnalysisContext, bindings map[string]string, preserve map[string]struct{}) Type {
	returnType := ApplyTemplateBindings(method.ReturnType, bindings)
	returnType = collapsePHPDocConditionalType(returnType, method.NativeReturnType)
	if indexed, ok := resolvePHPDocIndexedTypes(returnType, FileTypeContext{}); ok {
		returnType = indexed
	}
	return bindCalleeSignatureType(expandUnboundClassTemplatesExcept(returnType, method.DeclaringClass, ctx, preserve), method.DeclaringClass, calleeClass, ctx)
}

func inferredMethodReturnTypeForCall(method ResolvedMethod, calleeClass string, ctx *AnalysisContext, bindings map[string]string, preserve map[string]struct{}, args []ast.Node, scope *functionScope) Type {
	if method.ConditionalReturnType != "" {
		raw := ApplyTemplateBindings(method.ConditionalReturnType, bindings)
		if selected := phpDocConditionalReturnTypeForCall(raw, method.Params, args, scope, ctx); !selected.IsEmpty() {
			bound := expandUnboundClassTemplatesExcept(selected.String(), method.DeclaringClass, ctx, preserve)
			return bindCalleeSignatureType(bound, method.DeclaringClass, calleeClass, ctx)
		}
	}
	return inferredMethodReturnTypePreserving(method, calleeClass, ctx, bindings, preserve)
}

func bindCallSiteMethodTemplates(method ResolvedMethod, args []ast.Node, scope *functionScope, ctx *AnalysisContext, filename string) map[string]string {
	if len(method.Params) == 0 {
		return nil
	}
	if len(method.TemplateParams) != 0 {
		args = expandLiteralArgumentSpreads(args)
	}
	bindings := make(map[string]string)
	declared := make(map[string]string, len(method.TemplateParams))
	for index, name := range method.TemplateParams {
		bound := "mixed"
		if index < len(method.TemplateBounds) && strings.TrimSpace(method.TemplateBounds[index]) != "" {
			bound = method.TemplateBounds[index]
		}
		declared[name] = bound
	}
	for name, actual := range inferDeclaredCallSiteTemplates(method.Params, args, scope, ctx, declared) {
		bindings[name] = actual.String()
	}
	declaredNames := templateNames(method.TemplateParams)
	next := 0
	for _, argNode := range args {
		if _, ok := argNode.(*ast.UnpackedArgumentNode); ok {
			break
		}
		paramIndex := -1
		if named, ok := argNode.(*ast.NamedArgumentNode); ok {
			for idx, param := range method.Params {
				if strings.EqualFold(param.Name, named.Name) {
					paramIndex = idx
					break
				}
			}
		} else if next < len(method.Params) {
			paramIndex = next
			if !method.Params[paramIndex].IsVariadic {
				next++
			}
		}
		if paramIndex < 0 || paramIndex >= len(method.Params) {
			continue
		}
		argExpr := argumentValue(argNode)
		name := templateNameFromParamType(method.Params[paramIndex].Type, method.ReturnType, ctx)
		if name == "" && isKnownTemplateName(method.Params[paramIndex].Type, declaredNames) {
			name = method.Params[paramIndex].Type
		}
		directTemplate := isKnownTemplateName(method.Params[paramIndex].Type, declaredNames)
		callableReturn := EmptyType()
		if !directTemplate && phpDocUsesTemplate(method.Params[paramIndex].CallableReturnType, declaredNames) {
			callableReturn = inferCallableInvocationReturn(argExpr, scope, ctx)
			if template := method.Params[paramIndex].CallableReturnType; isKnownTemplateName(template, declaredNames) {
				name = template
			}
		}
		classStringParam := isKnownTemplateName(method.Params[paramIndex].Type, declaredNames) &&
			strings.Contains(declared[name], "class-string")
		if !classStringParam {
			if parts := splitTopLevelTypesMulti(method.Params[paramIndex].Type, '|'); parts != nil {
				for _, part := range parts {
					if isClassStringTemplateParam(part, method.ReturnType, ctx) {
						classStringParam = true
						break
					}
				}
			} else {
				classStringParam = isClassStringTemplateParam(method.Params[paramIndex].Type, method.ReturnType, ctx)
			}
		}
		if name != "" && (classStringParam || len(declared) == 0) {
			if className, ok := classNameFromClassStringArgument(argExpr, scope); ok {
				bindings[name] = className
				continue
			}
		}
		if phpDocUsesTemplate(method.Params[paramIndex].Type, declaredNames) ||
			(phpDocUsesTemplate(method.Params[paramIndex].CallableReturnType, declaredNames) && callableReturn.IsEmpty()) {
			continue
		}
		if name == "" && !callableReturn.IsEmpty() {
			name = openTemplateParamName(method.ReturnType, ctx)
		}
		if name == "" {
			continue
		}
		if isClassStringTemplateParam(method.Params[paramIndex].Type, method.ReturnType, ctx) {
			continue
		}
		if !callableReturn.IsEmpty() {
			if label := strings.TrimSpace(callableReturn.dnfString()); label != "" {
				bindings[name] = label
				continue
			}
		}
		actual := inferTypeWithFacts(filename, argExpr, scope, ctx)
		if label := strings.TrimSpace(actual.String()); label != "" {
			bindings[name] = label
		}
	}
	for _, param := range method.Params {
		name := templateNameFromParamType(param.Type, method.ReturnType, ctx)
		if name == "" {
			continue
		}
		if _, ok := bindings[name]; ok {
			continue
		}
		if _, known := declaredTemplateKey(name, declared); known && !isKnownTemplateName(param.Type, declaredNames) {
			continue
		}
		if param.HasDefault {
			bindings[name] = "null"
		}
	}
	if len(bindings) == 0 {
		return nil
	}
	return bindings
}

func bindTemplatesFromMatchingGenericTypes(expected, actual string, templates map[string]struct{}, bindings map[string]string) {
	expected = strings.TrimSpace(expected)
	actual = strings.TrimSpace(actual)
	if isKnownTemplateName(expected, templates) {
		if actual != "" {
			if _, exists := bindings[expected]; !exists {
				bindings[expected] = actual
			}
		}
		return
	}
	expectedInstance, expectedOK := parseExactGenericTypeFromString(expected)
	actualInstance, actualOK := parseExactGenericTypeFromString(actual)
	if !expectedOK || !actualOK || !strings.EqualFold(eraseGenericArgs(expectedInstance.ClassName), eraseGenericArgs(actualInstance.ClassName)) {
		return
	}
	if isBuiltinArrayGeneric(expectedInstance.ClassName) && len(expectedInstance.TypeArguments) == 2 && len(actualInstance.TypeArguments) == 1 {
		bindTemplatesFromMatchingGenericTypes(expectedInstance.TypeArguments[1], actualInstance.TypeArguments[0], templates, bindings)
		return
	}
	limit := len(expectedInstance.TypeArguments)
	if len(actualInstance.TypeArguments) < limit {
		limit = len(actualInstance.TypeArguments)
	}
	for i := 0; i < limit; i++ {
		bindTemplatesFromMatchingGenericTypes(expectedInstance.TypeArguments[i], actualInstance.TypeArguments[i], templates, bindings)
	}
}

func inferCallArgumentTypeString(filename string, expr ast.Node, scope *functionScope, ctx *AnalysisContext) string {
	if variable, ok := expr.(*ast.VariableNode); ok && scope != nil {
		if instance, found := scope.genericContext[variable.Name]; found && len(instance.TypeArguments) > 0 {
			arguments := make([]string, len(instance.TypeArguments))
			templates := make(map[string]struct{}, len(scope.templateBounds))
			for name := range scope.templateBounds {
				templates[name] = struct{}{}
			}
			for i, argument := range instance.TypeArguments {
				arguments[i] = normalizeTemplateAwareType(argument, scope.typeCtx, templates)
			}
			return instance.ClassName + "<" + strings.Join(arguments, ", ") + ">"
		}
	}
	return inferTypeWithFacts(filename, expr, scope, ctx).String()
}

func templateNameFromParamType(raw, methodReturnType string, ctx *AnalysisContext) string {
	if name := openTemplateParamName(raw, ctx); name != "" {
		return name
	}
	if name := templateNameFromCallableParamType(raw, ctx); name != "" {
		return name
	}
	instance, ok := parseExactGenericTypeFromString(strings.TrimPrefix(strings.TrimSpace(raw), "?"))
	if !ok || !strings.EqualFold(instance.ClassName, "class-string") || len(instance.TypeArguments) != 1 {
		return ""
	}
	inner := strings.TrimSpace(instance.TypeArguments[0])
	if idx := strings.LastIndex(inner, `\`); idx != -1 {
		inner = inner[idx+1:]
	}
	if name := openTemplateParamName(inner, ctx); name != "" {
		return name
	}
	// PHPUnit uses @template RealInstanceType, which is not a T-prefixed name.
	if isBindableClassStringTemplate(inner, methodReturnType, ctx) {
		return inner
	}
	return ""
}

func templateNameFromCallableParamType(raw string, ctx *AnalysisContext) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.ContainsAny(raw, "(<") {
		return ""
	}
	parts := splitTopLevelTypesMulti(raw, '|')
	if parts == nil {
		part := stripBalancedOuterTypeParens(raw)
		if ret := rawCallableReturnType(part); ret != "" {
			if name := openTemplateParamName(ret, ctx); name != "" {
				return name
			}
			if instance, ok := parseExactGenericTypeFromString(ret); ok && len(instance.TypeArguments) == 1 {
				if name := openTemplateParamName(instance.TypeArguments[0], ctx); name != "" {
					return name
				}
			}
		}
		if instance, ok := parseExactGenericTypeFromString(part); ok && len(instance.TypeArguments) == 1 {
			if name := openTemplateParamName(instance.TypeArguments[0], ctx); name != "" {
				return name
			}
		}
		return ""
	}
	for _, part := range parts {
		part = stripBalancedOuterTypeParens(strings.TrimSpace(part))
		if ret := rawCallableReturnType(part); ret != "" {
			if name := openTemplateParamName(ret, ctx); name != "" {
				return name
			}
			if instance, ok := parseExactGenericTypeFromString(ret); ok && len(instance.TypeArguments) == 1 {
				if name := openTemplateParamName(instance.TypeArguments[0], ctx); name != "" {
					return name
				}
			}
		}
		if instance, ok := parseExactGenericTypeFromString(part); ok && len(instance.TypeArguments) == 1 {
			if name := openTemplateParamName(instance.TypeArguments[0], ctx); name != "" {
				return name
			}
		}
	}
	return ""
}

func rawCallableReturnType(raw string) string {
	if strings.IndexByte(raw, '(') < 0 {
		return ""
	}
	raw = stripBalancedOuterTypeParens(strings.TrimSpace(raw))
	parts := splitTopLevelTypesMulti(raw, '|')
	if parts == nil {
		_, current, ok := phpDocCallableSignature(raw)
		if !ok {
			return ""
		}
		return current
	}
	result := ""
	for _, part := range parts {
		_, current, ok := phpDocCallableSignature(stripBalancedOuterTypeParens(strings.TrimSpace(part)))
		if !ok {
			continue
		}
		if result != "" && !sameResolvedType(result, current) {
			return ""
		}
		result = current
	}
	return result
}

func genericParentBinding(resolver SymbolResolver, className, methodName string) (string, []string) {
	if resolver == nil {
		return "", nil
	}
	resolvedClass, ok := resolveClassView(resolver, className)
	if !ok || len(resolvedClass.GenericParents) == 0 {
		return "", nil
	}
	var fallbackName string
	var fallbackArgs []string
	var declaringClass string
	if methodName != "" {
		if method, ok := resolver.ResolveMethod(className, methodName); ok {
			declaringClass = method.DeclaringClass
		}
	}
	for _, parent := range resolvedClass.GenericParents {
		if len(parent.TypeArguments) == 0 {
			continue
		}
		if fallbackArgs == nil {
			fallbackName = parent.Name
			fallbackArgs = parent.TypeArguments
		}
		parentName := strings.TrimPrefix(parent.Name, `\`)
		if declaringClass != "" && strings.EqualFold(parentName, strings.TrimPrefix(declaringClass, `\`)) {
			return parent.Name, parent.TypeArguments
		}
	}
	return fallbackName, fallbackArgs
}

func genericParentTypeArguments(resolver SymbolResolver, className, methodName string) []string {
	_, args := genericParentBinding(resolver, className, methodName)
	return args
}

func isBindableClassStringTemplate(name, methodReturnType string, ctx *AnalysisContext) bool {
	if name == "" || strings.ContainsAny(name, `\|<>()&`) {
		return false
	}
	if atom, ok := normalizeTypeAtom(name); ok && atom.kind == typeKindBuiltin {
		return false
	}
	if ctx != nil && ctx.Resolver != nil {
		if _, ok := resolveClassView(ctx.Resolver, name); ok {
			return false
		}
	}
	if !typeContainsIdentifier(methodReturnType, name) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func typeContainsIdentifier(raw, name string) bool {
	if raw == "" || name == "" {
		return false
	}
	for start := 0; start < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[start:])
		if !isTemplateIdentifierRune(r) {
			start += size
			continue
		}
		end := start + size
		for end < len(raw) {
			next, nextSize := utf8.DecodeRuneInString(raw[end:])
			if !isTemplateIdentifierRune(next) {
				break
			}
			end += nextSize
		}
		token := raw[start:end]
		if token == name || unqualifiedTypeName(token) == name {
			return true
		}
		start = end
	}
	return false
}

func isClassStringTemplateParam(raw, methodReturnType string, ctx *AnalysisContext) bool {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "?")
	instance, ok := parseExactGenericTypeFromString(raw)
	if !ok || !strings.EqualFold(instance.ClassName, "class-string") || len(instance.TypeArguments) != 1 {
		return false
	}
	inner := strings.TrimSpace(instance.TypeArguments[0])
	if openTemplateParamName(inner, ctx) != "" {
		return true
	}
	if idx := strings.LastIndex(inner, `\`); idx != -1 {
		inner = inner[idx+1:]
	}
	if openTemplateParamName(inner, ctx) != "" {
		return true
	}
	return isBindableClassStringTemplate(inner, methodReturnType, ctx)
}

func classNameFromClassStringArgument(expr ast.Node, scope *functionScope) (string, bool) {
	if className, ok := classNameFromClassStringExpr(expr, scope); ok {
		return className, true
	}
	if variable, ok := expr.(*ast.VariableNode); ok {
		if target, ok := classStringTarget(scope, variable.Name); ok {
			if className, single := target.SingleClassName(); single {
				return className, true
			}
		}
	}
	return "", false
}

func classNameFromClassStringExpr(expr ast.Node, scope *functionScope) (string, bool) {
	fetch, ok := expr.(*ast.ClassConstFetchNode)
	if !ok || !strings.EqualFold(fetch.Const, "class") {
		return "", false
	}
	className := fetch.Class
	currentName := ""
	if scope != nil {
		currentName = scope.className
		switch asciiLowerIdent(strings.TrimPrefix(fetch.Class, `\`)) {
		case "self", "static":
			className = currentName
		default:
			className = scope.typeCtx.resolveClassLike(fetch.Class)
		}
	}
	className = strings.TrimPrefix(className, `\`)
	if className == "" || isSpecialClassName(className) {
		return "", false
	}
	return className, true
}

func openTemplateParamName(raw string, ctx *AnalysisContext) string {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "?"))
	if raw == "" || strings.ContainsAny(raw, `\|&<>()`) {
		return ""
	}
	if !isPHPDocTemplateIdentifier(raw) {
		return ""
	}
	if atom, ok := normalizeTypeAtom(raw); ok && atom.kind == typeKindBuiltin {
		return ""
	}
	return raw
}

func isPHPDocTemplateIdentifier(name string) bool {
	if name == "T" || name == "t" {
		return true
	}
	if len(name) < 2 || (name[0] != 'T' && name[0] != 't') {
		return false
	}
	second := name[1]
	return second >= 'A' && second <= 'Z'
}

func inferMethodCallType(node *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext) Type {
	return inferMethodCallTypeInFile("", node, scope, ctx)
}

func conditionIsAndChain(node ast.Node) bool {
	binary, ok := node.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	return binary.Operator == "&&" || binary.Operator == "and"
}

func constructorPreviousArg(node *ast.NewNode) ast.Node {
	if node == nil {
		return nil
	}
	for _, arg := range node.Args {
		named, ok := arg.(*ast.NamedArgumentNode)
		if ok && strings.EqualFold(named.Name, "previous") {
			return named.Value
		}
	}
	positional := 0
	for _, arg := range node.Args {
		if _, ok := arg.(*ast.NamedArgumentNode); ok {
			continue
		}
		if positional == 2 {
			return arg
		}
		positional++
	}
	return nil
}

func exceptionSourceFromReceiver(receiver ast.Node, scope *functionScope) *ast.NewNode {
	if scope == nil {
		return nil
	}
	switch n := receiver.(type) {
	case *ast.VariableNode:
		return scope.exceptionSource(n.Name)
	case *ast.MethodCallNode:
		if !strings.EqualFold(n.Method, "getPrevious") {
			return nil
		}
		inner := exceptionSourceFromReceiver(n.Object, scope)
		arg := argumentValue(constructorPreviousArg(inner))
		variable, ok := arg.(*ast.VariableNode)
		if !ok {
			return nil
		}
		return scope.exceptionSource(variable.Name)
	default:
		return nil
	}
}

func inferExceptionPreviousType(filename string, receiver ast.Node, scope *functionScope, ctx *AnalysisContext) Type {
	arg := argumentValue(constructorPreviousArg(exceptionSourceFromReceiver(receiver, scope)))
	if arg == nil {
		return EmptyType()
	}
	return inferTypeWithFacts(filename, arg, scope, ctx)
}

func inferMethodCallTypeInFile(filename string, node *ast.MethodCallNode, scope *functionScope, ctx *AnalysisContext) Type {
	if node == nil {
		return MixedType()
	}
	preserve := classTemplatePreserveSet(scope, ctx)
	if strings.EqualFold(node.Method, "getPrevious") {
		if previous := inferExceptionPreviousType(filename, node.Object, scope, ctx); !previous.IsEmpty() {
			return previous
		}
	}
	if object, ok := node.Object.(*ast.VariableNode); ok && object.Name == "this" {
		callee := ""
		if scope != nil {
			callee = scope.className
		}
		if scope != nil && ctx != nil && ctx.Resolver != nil {
			if method, ok := ctx.Resolver.ResolveMethod(scope.className, node.Method); ok {
				return inferredMethodReturnTypeForCall(method, callee, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), preserve, node.Args, scope)
			}
		}
		if method, ok := resolveSameClassMethod(scope, node.Method); ok {
			return inferredMethodReturnTypeForCall(method, callee, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), preserve, node.Args, scope)
		}
	}

	if scope != nil && ctx != nil {
		if varNode, ok := node.Object.(*ast.VariableNode); ok {
			if genInst, hasGeneric := scope.genericContext[varNode.Name]; hasGeneric {
				if method, ok := resolveMethodWithGenerics(ctx.Resolver, genInst.ClassName, node.Method, genInst.TypeArguments); ok {
					callPreserve := mergeTemplateNames(copyTemplateNameSet(preserve), templateNamesFromMap(unboundTemplateArgNames(genInst.TypeArguments, ctx)))
					return inferredMethodReturnTypeForCall(method, genInst.ClassName, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), callPreserve, node.Args, scope)
				}
			}
		}
	}

	objectType := inferType(node.Object, scope, ctx)
	objectType = objectType.asPhpunitMockIntersection()
	className, typeArgs, ok := genericReceiver(objectType)
	if !ok {
		return MixedType()
	}
	if len(typeArgs) == 0 && ctx != nil && ctx.Resolver != nil {
		if parentName, parentArgs := genericParentBinding(ctx.Resolver, className, node.Method); len(parentArgs) > 0 {
			if parentName != "" {
				className = parentName
			}
			typeArgs = parentArgs
		}
	}
	preserve = mergeTemplateNames(preserve, templateNamesSlice(unboundTemplateArgNames(typeArgs, ctx)))
	if scope != nil && strings.EqualFold(className, scope.className) {
		if method, ok := resolveSameClassMethod(scope, node.Method); ok {
			return inferredMethodReturnTypeForCall(method, className, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), preserve, node.Args, scope)
		}
	}
	if ctx != nil && ctx.Resolver != nil {
		if method, ok := resolveMethodWithGenerics(ctx.Resolver, className, node.Method, typeArgs); ok {
			return inferredMethodReturnTypeForCall(method, className, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), preserve, node.Args, scope)
		}
	}
	if scope != nil {
		if classData, ok := analysisClassScopeDataByName(ctx, className, scope.typeCtx); ok {
			if method, ok := classData.methods[asciiLowerIdent(node.Method)]; ok {
				return inferredMethodReturnTypeForCall(method, className, ctx, bindCallSiteMethodTemplates(method, node.Args, scope, ctx, filename), preserve, node.Args, scope)
			}
		}
	}
	return MixedType()
}

func copyTemplateNameSet(src map[string]struct{}) map[string]struct{} {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]struct{}, len(src))
	for name := range src {
		dst[name] = struct{}{}
	}
	return dst
}

func templateNamesFromMap(src map[string]struct{}) []string {
	if len(src) == 0 {
		return nil
	}
	names := make([]string, 0, len(src))
	for name := range src {
		names = append(names, name)
	}
	return names
}

func templateNamesSlice(src map[string]struct{}) []string {
	return templateNamesFromMap(src)
}

func resolveSameClassMethod(scope *functionScope, methodName string) (ResolvedMethod, bool) {
	if scope == nil {
		return ResolvedMethod{}, false
	}
	method, ok := scope.methods[asciiLowerIdent(methodName)]
	return method, ok
}

func resolveSameClassPropertyType(scope *functionScope, propertyName string) (Type, bool) {
	if scope == nil {
		return EmptyType(), false
	}
	propertyType, ok := scope.propertyDecls[propertyName]
	return propertyType, ok
}

func init() {
	RegisterAnalysisRuleWithLevel(voidPureCode, 2, "level2", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
		return filterIssuesByCode(returnTypeIssuesForFile(filename, nodes, ctx), voidPureCode)
	})
	RegisterAnalysisRuleWithLevel(returnVoidCode, 3, "level3", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
		return filterIssuesByCode(returnTypeIssuesForFile(filename, nodes, ctx), returnVoidCode)
	})
	RegisterAnalysisRuleWithLevel(returnNeverCode, 3, "level3", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
		return filterIssuesByCode(returnTypeIssuesForFile(filename, nodes, ctx), returnNeverCode)
	})
	RegisterAnalysisRuleWithLevel("A.RETURN.TYPE", 3, "level3", func(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
		rule := &ReturnTypeRule{}
		return filterIssuesByCode(rule.CheckIssues(nodes, filename, ctx), "A.RETURN.TYPE")
	})
}

func scopeTemplateNames(scope *functionScope) map[string]struct{} {
	if scope == nil || len(scope.templateBounds) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(scope.templateBounds))
	for name := range scope.templateBounds {
		names[name] = struct{}{}
	}
	return names
}
