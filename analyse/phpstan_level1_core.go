package analyse

import (
	"fmt"
	"strings"

	"github.com/ayanozturk/tusk/ast"
)

const level1CoreCode = "Level1.Core"

// checkLevel1Core collects the remaining level-1 PHPStan checks in one
// context-aware AST pass so this compatibility slice does not add separate
// whole-file walks for constants, unused captures, and nullability checks.
func checkLevel1Core(filename string, nodes []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	if ctx == nil {
		ctx = &AnalysisContext{}
	}
	ft := analysisFileTypeContext(ctx, nodes)
	functionNames := make(map[*ast.IdentifierNode]struct{})
	classReferences := make(map[*ast.IdentifierNode]struct{})
	usedByFunction := make(map[*ast.FunctionNode]map[string]struct{})
	functionOrder := make([]*ast.FunctionNode, 0)
	type owner struct {
		class     *ast.ClassNode
		namespace string
	}
	classByFunction := make(map[*ast.FunctionNode]owner)
	markUsed := func(fn *ast.FunctionNode, name string) {
		if fn == nil || name == "" {
			return
		}
		if _, tracked := classByFunction[fn]; !tracked {
			return
		}
		if usedByFunction[fn] == nil {
			usedByFunction[fn] = make(map[string]struct{})
		}
		usedByFunction[fn][name] = struct{}{}
	}
	var issues []AnalysisIssue
	walkAllWithFileContext(nodes, ft, ctx, func(node ast.Node, class *ast.ClassNode, fn *ast.FunctionNode, nodeFT FileTypeContext) {
		switch n := node.(type) {
		case *ast.FunctionNode:
			// Only these declarations consume per-function variable-use facts.
			if _, seen := classByFunction[n]; !seen && (len(n.Uses) > 0 || class != nil && len(n.Params) > 0 && strings.EqualFold(n.Name, "__construct")) {
				functionOrder = append(functionOrder, n)
				classByFunction[n] = owner{class, nodeFT.Namespace}
			}
			// A nested closure capture counts as a use in its containing body.
			if fn != nil && n != fn {
				for _, capture := range n.Uses {
					markUsed(fn, capture.Name)
				}
			}
		case *ast.VariableNode:
			// PHPStan's unused-parameter check treats any variable occurrence
			// in the body, including a write target, as a use.
			markUsed(fn, n.Name)
		case *ast.FunctionCallNode:
			if name, ok := n.Name.(*ast.IdentifierNode); ok {
				functionNames[name] = struct{}{}
			}
			callName := strings.ToLower(functionCallName(n))
			if (callName == "isset" || callName == "empty") && fn != nil {
				scope := analysisFunctionScope(ctx, class, fn, nodeFT)
				for _, arg := range n.Args {
					appendLevel1NullableCheck(filename, arg, callName, scope, ctx, &issues)
				}
			}
		case *ast.BinaryExpr:
			if strings.EqualFold(n.Operator, "instanceof") {
				if className, ok := n.Right.(*ast.IdentifierNode); ok {
					classReferences[className] = struct{}{}
				}
			}
			if n.Operator == "??" && fn != nil {
				scope := analysisFunctionScope(ctx, class, fn, nodeFT)
				appendLevel1NullableCheck(filename, n.Left, "coalesce", scope, ctx, &issues)
			}
		case *ast.IdentifierNode:
			if _, isFunctionName := functionNames[n]; isFunctionName || ctx.Resolver == nil {
				return
			}
			if _, isClassReference := classReferences[n]; isClassReference {
				return
			}
			if strings.EqualFold(n.Value, "true") || strings.EqualFold(n.Value, "false") || strings.EqualFold(n.Value, "null") {
				return
			}
			if isMagicConstantName(n.Value) || strings.EqualFold(n.Value, "default") {
				return
			}
			if !globalConstantExists(n.Value, nodeFT, ctx.Resolver) {
				issues = append(issues, AnalysisIssue{Filename: filename, Line: n.Pos.Line, Column: n.Pos.Column, Code: level1CoreCode, Message: fmt.Sprintf("Constant %s not found.", n.Value)})
			}
		}
	})

	var attributes map[*ast.ClassNode]bool
	scannedAttributes := false
	for _, fn := range functionOrder {
		used := usedByFunction[fn]
		decl := classByFunction[fn]
		class := decl.class
		if class != nil && strings.EqualFold(fn.Name, "__construct") {
			var className string
			for _, rawParam := range fn.Params {
				param, ok := rawParam.(*ast.ParamNode)
				if !ok || param.IsPromoted {
					continue
				}
				if _, isUsed := used[param.Name]; isUsed {
					continue
				}
				// Only inspect declaration lists if a parameter would be reported.
				if className == "" {
					if !scannedAttributes {
						attributes = collectAttributeClasses(nodes, ft, ctx.namespaceContextByNode, nil)
						scannedAttributes = true
					}
					if attributes[class] {
						break
					}
					className = resolveClassLikeInContext(decl.namespace, nil, class.Name)
				}
				issues = append(issues, AnalysisIssue{Filename: filename, Line: param.Pos.Line, Column: param.Pos.Column, Code: level1CoreCode, Message: fmt.Sprintf("Constructor of class %s has an unused parameter $%s.", className, param.Name)})
			}
		}
		for _, capture := range fn.Uses {
			if _, isUsed := used[capture.Name]; isUsed && !captureReplacedAtEntry(fn, capture) {
				continue
			}
			issues = append(issues, AnalysisIssue{Filename: filename, Line: capture.Pos.Line, Column: capture.Pos.Column, Code: level1CoreCode, Message: fmt.Sprintf("Anonymous function has an unused use $%s.", capture.Name)})
		}
	}
	return issues
}

// A direct literal assignment at entry kills a by-value capture before
// any read. Keep reference writes and expressions that may read the input.
func captureReplacedAtEntry(fn *ast.FunctionNode, capture ast.ClosureUse) bool {
	if capture.ByRef || len(fn.Body) == 0 {
		return false
	}
	stmt := fn.Body[0]
	if expr, ok := stmt.(*ast.ExpressionStmt); ok {
		stmt = expr.Expr
	}
	assign, ok := stmt.(*ast.AssignmentNode)
	if !ok || assign.Operator != "=" {
		return false
	}
	target, ok := assign.Left.(*ast.VariableNode)
	if !ok || target.Name != capture.Name {
		return false
	}
	switch assign.Right.(type) {
	case *ast.IntegerNode, *ast.FloatNode, *ast.BooleanNode, *ast.NullNode, *ast.StringNode, *ast.IntegerLiteral, *ast.StringLiteral, *ast.BooleanLiteral, *ast.FloatLiteral, *ast.NullLiteral:
		return true
	}
	return false
}

func isMagicConstantName(name string) bool {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "__LINE__", "__FILE__", "__DIR__", "__FUNCTION__", "__CLASS__", "__TRAIT__", "__METHOD__", "__NAMESPACE__":
		return true
	default:
		return false
	}
}

// Class attributes are lowered as consecutive siblings before their
// declaration. Only descend into namespaces, never into method bodies.
func collectAttributeClasses(nodes []ast.Node, ft FileTypeContext, namespaces map[*ast.NamespaceNode]FileTypeContext, classes map[*ast.ClassNode]bool) map[*ast.ClassNode]bool {
	marker := false
	for _, node := range nodes {
		switch n := node.(type) {
		case *ast.AttributeNode:
			marker = marker || strings.EqualFold(ft.resolveClassLike(n.Name), "Attribute")
			continue
		case *ast.ClassNode:
			if marker {
				if classes == nil {
					classes = make(map[*ast.ClassNode]bool)
				}
				classes[n] = true
			}
		case *ast.NamespaceNode:
			classes = collectAttributeClasses(n.Body, namespaceTypeContext(n, namespaces), namespaces, classes)
		}
		marker = false
	}
	return classes
}

func globalConstantExists(name string, ft FileTypeContext, resolver SymbolResolver) bool {
	if resolver == nil {
		return false
	}
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, `\`) {
		return resolver.ConstantExists(strings.TrimPrefix(name, `\`))
	}
	if alias, ok := ft.ConstAliases[asciiLowerIdent(name)]; ok {
		return resolver.ConstantExists(alias)
	}
	if ft.Namespace != "" && resolver.ConstantExists(ft.Namespace+`\`+name) {
		return true
	}
	return resolver.ConstantExists(name)
}

func appendLevel1NullableCheck(filename string, expr ast.Node, kind string, scope *functionScope, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	variable, ok := expr.(*ast.VariableNode)
	if !ok || scope == nil {
		return
	}
	typ := inferTypeWithFacts(filename, variable, scope, ctx)
	if typ.IsEmpty() || typ.hasBuiltin("mixed") {
		return
	}
	message := ""
	switch kind {
	case "isset":
		if !typ.hasBuiltin("null") {
			message = fmt.Sprintf("Variable $%s in isset() always exists and is not nullable.", variable.Name)
		}
	case "coalesce":
		if !typ.hasBuiltin("null") {
			message = fmt.Sprintf("Variable $%s on left side of ?? always exists and is not nullable.", variable.Name)
		}
	case "empty":
		if typ.hasBuiltin("null") {
			return
		}
		// A local PHP array can be populated after its empty literal or empty
		// shape is inferred. Without a stable point-in-time mutation proof,
		// empty-array alone is not enough to claim that empty($value) is true.
		if typ.hasBuiltin("empty-array") {
			return
		}
		if definitelyTruthyForEmptyCheck(typ) {
			message = fmt.Sprintf("Variable $%s in empty() always exists and is not falsy.", variable.Name)
		} else if definitelyFalseyForEmptyCheck(typ) {
			message = fmt.Sprintf("Variable $%s in empty() always exists and is always falsy.", variable.Name)
		}
	}
	if message == "" {
		return
	}
	*issues = append(*issues, AnalysisIssue{Filename: filename, Line: expr.GetPos().Line, Column: expr.GetPos().Column, Code: level1CoreCode, Message: message})
}

func definitelyTruthyForEmptyCheck(typ Type) bool {
	if typ.IsEmpty() {
		return false
	}
	for key, atom := range typ.atoms {
		if atom.kind == typeKindClass {
			continue
		}
		switch key {
		case "true", "positive-int", "negative-int", "non-empty-string", "non-empty-array":
		default:
			return false
		}
	}
	return true
}

func definitelyFalseyForEmptyCheck(typ Type) bool {
	if typ.IsEmpty() {
		return false
	}
	for key := range typ.atoms {
		switch key {
		case "false", "null", "empty-string", "empty-array":
		default:
			return false
		}
	}
	return true
}

func init() {
	RegisterAnalysisRuleWithLevel(level1CoreCode, 1, "level1", checkLevel1Core)
}
