package analyse

import (
	"fmt"
	"github.com/ayanozturk/tusk/ast"
	"strings"
)

func appendDuplicateClassIssues(filename string, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if ctx == nil || ctx.Resolver == nil {
		return
	}
	for _, duplicate := range ctx.Resolver.DuplicateClasses(filename) {
		*issues = append(*issues, issue(filename, duplicate.Pos, level0ClassModelCode, fmt.Sprintf("Duplicate declaration of class %s.", duplicate.Name)))
	}
}

func appendClassModelOnNode(filename string, node ast.Node, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	appendClassModelOnNodeWithConstantCoverage(filename, node, ft, ctx, false, false, issues)
}

func appendClassModelOnNodeWithConstantCoverage(filename string, node ast.Node, ft FileTypeContext, ctx *AnalysisContext, directClassConstants, directAbstractPrivate bool, issues *[]AnalysisIssue) {
	if ctx == nil || ctx.Resolver == nil {
		return
	}
	switch n := node.(type) {
	case *ast.ClassNode:
		appendClassDeclarationIssues(filename, n, ft, ctx, directClassConstants, directAbstractPrivate, issues)
	case *ast.InterfaceNode:
		interfaceName := ft.resolveClassLike(n.Name)
		appendInterfaceParentIssues(filename, interfaceName, n, ft, ctx, issues)
		checkInterfaceMemberLegality(filename, interfaceName, n, issues)
	case *ast.TraitUseNode:
		appendTraitUseIssues(filename, n, ft, ctx, issues)
	case *ast.EnumNode:
		enumName := ft.resolveClassLike(n.Name)
		checkEnumLegality(filename, enumName, n, issues)
	}
}

func appendClassDeclarationIssues(filename string, n *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext, directClassConstants, directAbstractPrivate bool, issues *[]AnalysisIssue) {
	className := ft.resolveClassLike(n.Name)
	if n.Modifiers.HasName("final") && n.Modifiers.HasName("abstract") {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s cannot be both final and abstract.", className)))
	}
	appendClassParentIssues(filename, className, n, ft, ctx, issues)
	appendClassImplementsIssues(filename, className, n, ft, ctx, issues)
	checkClassMethodLegality(filename, className, n, ctx, directAbstractPrivate, issues)
	checkConsistentConstructorLegality(filename, className, n, ctx, issues)
	checkClassConstantLegality(filename, className, n, ctx, directClassConstants, issues)
	checkReadonlyClassProperties(filename, className, n, ctx, issues)
	checkReadonlyPropertyInitialization(filename, className, n, issues)
}

func appendClassParentIssues(filename, className string, n *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if n.Extends == "" {
		return
	}
	parentName := ft.resolveClassLike(n.Extends)
	parent, ok := resolveClassView(ctx.Resolver, parentName)
	if !ok {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s extends unknown class %s.", className, parentName)))
		return
	}
	if parent.Kind != "class" {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s extends %s %s.", className, parent.Kind, parent.Name)))
		return
	}
	if parent.Final {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s extends final class %s.", className, parent.Name)))
	}
	classReadonly := n.Modifiers.HasName("readonly")
	if classReadonly && !parent.Readonly {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Readonly class %s cannot extend non-readonly class %s.", className, parent.Name)))
	}
	if !classReadonly && parent.Readonly {
		*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Non-readonly class %s cannot extend readonly class %s.", className, parent.Name)))
	}
}

func appendClassImplementsIssues(filename, className string, n *ast.ClassNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for _, implemented := range n.Implements {
		ifaceName := ft.resolveClassLike(implemented)
		if iface, ok := resolveClassView(ctx.Resolver, ifaceName); !ok {
			*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s implements unknown interface %s.", className, ifaceName)))
		} else if iface.Kind != "interface" {
			*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Class %s implements %s %s.", className, iface.Kind, iface.Name)))
		}
	}
}

func appendTraitUseIssues(filename string, n *ast.TraitUseNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for _, trait := range n.Traits {
		traitName := ft.resolveClassLike(trait)
		if resolved, ok := resolveClassView(ctx.Resolver, traitName); !ok {
			*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("Trait %s not found.", traitName)))
		} else if resolved.Kind != "trait" {
			*issues = append(*issues, issueSpan(filename, n, level0ClassModelCode, fmt.Sprintf("%s %s used as trait.", titleKind(resolved.Kind), resolved.Name)))
		}
	}
}

func checkClassMethodLegality(filename, className string, class *ast.ClassNode, ctx *AnalysisContext, directAbstractPrivate bool, issues *[]AnalysisIssue) {
	isAbstractClass := class.Modifiers.HasName("abstract")
	for _, methodNode := range class.Methods {
		method, ok := methodNode.(*ast.FunctionNode)
		if !ok {
			continue
		}
		if strings.EqualFold(method.Name, "__construct") && method.ReturnType != nil {
			*issues = append(*issues, issueSpan(filename, method, level0ClassModelCode, fmt.Sprintf("Constructor %s::__construct() cannot have a return type.", className)))
		}
		if hasModifier(method.Modifiers, "abstract") {
			appendAbstractClassMethodLegality(filename, className, method, isAbstractClass, directAbstractPrivate, issues)
			continue
		}
		if class.Extends == "" {
			continue
		}
		if parentMethod, ok := finalMethodInAncestors(ctx.Resolver, className, method.Name); ok {
			*issues = append(*issues, issueSpan(filename, method, level0ClassModelCode, fmt.Sprintf("Cannot override final method %s::%s().", parentMethod.DeclaringClass, parentMethod.Name)))
		}
	}
	if !isAbstractClass && (class.Extends != "" || len(class.Implements) != 0) {
		checkRequiredMethodImplementations(filename, className, class.GetPos(), ctx, issues)
	}
}

func appendAbstractClassMethodLegality(filename, owner string, method *ast.FunctionNode, isAbstractClass, directAbstractPrivate bool, issues *[]AnalysisIssue) {
	if !isAbstractClass {
		*issues = append(*issues, issueSpan(filename, method, level0ClassModelCode, fmt.Sprintf("Class %s has abstract method %s() but is not abstract.", owner, method.Name)))
	} else if !directAbstractPrivate && method.Modifiers.Visibility() == "private" {
		*issues = append(*issues, attributedMethodIssue(filename, method, method.Attributes, abstractPrivateMethodMessage(owner, method.Name)))
	}
	if hasModifier(method.Modifiers, "final") {
		*issues = append(*issues, issueSpan(filename, method, level0ClassModelCode, fmt.Sprintf("Abstract method %s::%s() cannot be final.", owner, method.Name)))
	}
}

func checkClassConstantLegality(filename, className string, class *ast.ClassNode, ctx *AnalysisContext, directClassConstants bool, issues *[]AnalysisIssue) {
	if len(class.Constants) == 0 {
		return
	}
	// Resolve the class once, rather than doing the same lookup for each
	// constant in a root class. Use the indexed declaration, not the AST
	// header, so duplicate-name and external resolver behavior is preserved.
	indexed, ok := resolveClassView(ctx.Resolver, className)
	canOverride := ok && len(indexed.Extends) != 0
	if directClassConstants && !canOverride {
		return
	}
	for _, constNode := range class.Constants {
		constant, ok := constNode.(*ast.ConstantNode)
		if !ok {
			continue
		}
		if !directClassConstants && hasModifier(constant.Modifiers, "final") && constant.Modifiers.Visibility() == "private" {
			*issues = append(*issues, issueSpan(filename, constant, level0ClassModelCode, finalPrivateConstantMessage(className, constant.Name)))
		}
		if canOverride {
			if parentConstant, ok := finalConstantInAncestors(ctx.Resolver, className, constant.Name); ok {
				*issues = append(*issues, issueSpan(filename, constant, level0ClassModelCode, fmt.Sprintf("Cannot override final constant %s::%s.", parentConstant.DeclaringClass, parentConstant.Name)))
			}
		}
	}
}

func checkConsistentConstructorLegality(filename, className string, class *ast.ClassNode, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if hasPHPStanConsistentConstructorTag(class.PHPDoc) && hasPrivateConstructor(ctx.Resolver, className) && !class.Modifiers.HasName("final") {
		*issues = append(*issues, issueSpan(filename, class, level0ClassModelCode, fmt.Sprintf("Class %s has @phpstan-consistent-constructor but its constructor is private.", className)))
	}
	if class.Extends == "" {
		return
	}
	required, ok := consistentConstructorInAncestors(ctx.Resolver, className)
	if !ok {
		return
	}
	implemented, ok := ownConstructor(ctx.Resolver, className)
	if !ok {
		return
	}
	pos := constructorPos(class)
	checkConstructorVisibilityCompatibility(filename, pos, className, required, implemented, issues)
	checkRequiredMethodSignature(filename, pos, className, required, implemented, ctx, issues)
}

func appendInterfaceParentIssues(filename, interfaceName string, iface *ast.InterfaceNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for _, parent := range iface.Extends {
		parentName := ft.resolveClassLike(parent)
		if resolved, ok := resolveClassView(ctx.Resolver, parentName); !ok {
			*issues = append(*issues, issueSpan(filename, iface, level0ClassModelCode, fmt.Sprintf("Interface %s extends unknown interface %s.", interfaceName, parentName)))
		} else if resolved.Kind != "interface" {
			*issues = append(*issues, issueSpan(filename, iface, level0ClassModelCode, fmt.Sprintf("Interface %s extends %s %s.", interfaceName, resolved.Kind, resolved.Name)))
		}
	}
}

func interfaceMethodVisibilityMessage(owner, method string) string {
	return "Method " + owner + "::" + method + "() cannot use non-public visibility in interface."
}

func checkInterfaceMemberLegality(filename, interfaceName string, iface *ast.InterfaceNode, issues *[]AnalysisIssue) {
	for _, member := range iface.Members {
		switch n := member.(type) {
		case *ast.InterfaceMethodNode:
			appendInterfaceMethodLegality(filename, interfaceName, n, issues)
		case *ast.ConstantNode:
			appendInterfaceConstantVisibility(filename, interfaceName, n, issues)
		}
	}
}

func appendInterfaceMethodLegality(filename, owner string, n *ast.InterfaceMethodNode, issues *[]AnalysisIssue) {
	visibility := n.Modifiers.Visibility()
	if visibility == "" || visibility == "public" {
		return
	}
	finding := attributedMethodIssue(filename, n, n.Attributes, interfaceMethodVisibilityMessage(owner, n.Name))
	*issues = append(*issues, finding)
	// A declaration with no explicit abstract modifier is not considered
	// abstract by this rule, even in an interface.
	if visibility == "private" && n.Modifiers.HasName("abstract") {
		finding.Message = abstractPrivateMethodMessage(owner, n.Name)
		*issues = append(*issues, finding)
	}
}

func attributedMethodIssue(filename string, method ast.Node, attributes []ast.Node, message string) AnalysisIssue {
	finding := issueSpan(filename, method, level0ClassModelCode, message)
	if len(attributes) > 0 {
		pos := attributes[0].GetPos()
		finding.Line, finding.Column = pos.Line, pos.Column
	}
	return finding
}

func appendInterfaceConstantVisibility(filename, interfaceName string, constant *ast.ConstantNode, issues *[]AnalysisIssue) {
	if v := constant.Modifiers.Visibility(); v != "" && v != "public" {
		*issues = append(*issues, issueSpan(filename, constant, level0ClassModelCode, fmt.Sprintf("Interface constant %s::%s must be public.", interfaceName, constant.Name)))
	}
}

func checkReadonlyClassProperties(filename, className string, class *ast.ClassNode, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	classReadonly := class.Modifiers.HasName("readonly")
	for _, propNode := range class.Properties {
		property, ok := propNode.(*ast.PropertyNode)
		if !ok {
			continue
		}
		if class.Extends != "" {
			parentName := ""
			if resolved, ok := resolveClassView(ctx.Resolver, className); ok && len(resolved.Extends) > 0 {
				parentName = resolved.Extends[0]
			}
			if parentName == "" {
				continue
			}
			if parentProperty, ok := ctx.Resolver.ResolveProperty(parentName, property.Name); ok && parentProperty.Readonly && !property.IsReadonly && !classReadonly {
				*issues = append(*issues, issueSpan(filename, property, level0ClassModelCode, fmt.Sprintf("Property %s::$%s overriding readonly property must be readonly.", className, property.Name)))
			}
		}
	}
}

func checkReadonlyPropertyInitialization(filename, className string, class *ast.ClassNode, issues *[]AnalysisIssue) {
	if class == nil || issues == nil {
		return
	}
	classReadonly := class.Modifiers.HasName("readonly")
	constructor := classConstructor(class)
	for _, member := range class.Properties {
		property, ok := member.(*ast.PropertyNode)
		if !ok || property.IsStatic || !(property.IsReadonly || classReadonly) || property.DefaultValue != nil {
			continue
		}
		if promotedReadonlyPropertyInitialized(constructor, property.Name) || constructorDefinitelyInitializesThisProperty(constructor, property.Name) {
			continue
		}
		*issues = append(*issues, issueSpan(filename, property, level0ClassModelCode, fmt.Sprintf(
			"Class %s has an uninitialized readonly property $%s. Assign it in the constructor.", className, property.Name,
		)))
	}
}

func classConstructor(class *ast.ClassNode) *ast.FunctionNode {
	if class == nil {
		return nil
	}
	for _, member := range class.Methods {
		if method, ok := member.(*ast.FunctionNode); ok && strings.EqualFold(method.Name, "__construct") {
			return method
		}
	}
	return nil
}

func promotedReadonlyPropertyInitialized(constructor *ast.FunctionNode, name string) bool {
	if constructor == nil {
		return false
	}
	for _, member := range constructor.Params {
		parameter, ok := member.(*ast.ParamNode)
		if ok && parameter.IsPromoted && parameter.Name == name {
			return true
		}
	}
	return false
}

func constructorDefinitelyInitializesThisProperty(constructor *ast.FunctionNode, name string) bool {
	return constructor != nil && statementsDefinitelyAssignThisProperty(constructor.Body, name)
}

func statementsDefinitelyAssignThisProperty(statements []ast.Node, name string) bool {
	for _, statement := range statements {
		switch node := statement.(type) {
		case *ast.ExpressionStmt:
			if assignment, ok := node.Expr.(*ast.AssignmentNode); ok && assignment.Operator == "=" {
				if property, ok := directThisPropertyName(assignment.Left); ok && property == name {
					return true
				}
			}
		case *ast.BlockNode:
			if statementsDefinitelyAssignThisProperty(node.Statements, name) {
				return true
			}
		case *ast.IfNode:
			if node.Else == nil || !statementsDefinitelyAssignThisProperty(node.Body, name) || !statementsDefinitelyAssignThisProperty(node.Else.Body, name) {
				continue
			}
			allBranchesAssign := true
			for _, branch := range node.ElseIfs {
				if branch == nil || !statementsDefinitelyAssignThisProperty(branch.Body, name) {
					allBranchesAssign = false
					break
				}
			}
			if allBranchesAssign {
				return true
			}
		case *ast.TryNode:
			// A guaranteed assignment in finally runs after normal completion,
			// a caught exception, or an exception escaping the constructor.
			if statementsDefinitelyAssignThisProperty(node.Finally, name) {
				return true
			}
			// Otherwise, require the try body and every catch body to guarantee
			// initialization before accepting the constructor path.
			allBranchesAssign := statementsDefinitelyAssignThisProperty(node.Body, name)
			for _, catch := range node.Catches {
				if catch == nil || !statementsDefinitelyAssignThisProperty(catch.Body, name) {
					allBranchesAssign = false
					break
				}
			}
			if allBranchesAssign {
				return true
			}
		case *ast.DoWhileNode:
			if statementsDefinitelyAssignThisProperty(node.Body, name) {
				return true
			}
		}
	}
	return false
}

// ancestorRecursionGuard bounds recursive ancestor walks so a self-referential
// or cyclic "extends" chain in indexed (possibly invalid) PHP source cannot
// cause unbounded recursion and crash the analyser with a stack overflow.
func finalMethodInAncestors(resolver SymbolResolver, className, methodName string) (ResolvedMethod, bool) {
	return finalMethodInAncestorsSeen(resolver, className, methodName, map[string]struct{}{})
}

func finalMethodInAncestorsSeen(resolver SymbolResolver, className, methodName string, seen map[string]struct{}) (ResolvedMethod, bool) {
	if resolver == nil {
		return ResolvedMethod{}, false
	}
	key := indexKey(className)
	if _, visited := seen[key]; visited {
		return ResolvedMethod{}, false
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return ResolvedMethod{}, false
	}
	for _, parent := range class.Extends {
		if method, ok := resolveOwnMethodView(resolver, parent, methodName); ok && method.Final {
			return method, true
		}
		if method, ok := finalMethodInAncestorsSeen(resolver, parent, methodName, seen); ok {
			return method, true
		}
	}
	return ResolvedMethod{}, false
}

func finalConstantInAncestors(resolver SymbolResolver, className, constName string) (ResolvedConstant, bool) {
	return finalConstantInAncestorsSeen(resolver, className, constName, map[string]struct{}{})
}

func finalConstantInAncestorsSeen(resolver SymbolResolver, className, constName string, seen map[string]struct{}) (ResolvedConstant, bool) {
	if resolver == nil {
		return ResolvedConstant{}, false
	}
	key := indexKey(className)
	if _, visited := seen[key]; visited {
		return ResolvedConstant{}, false
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return ResolvedConstant{}, false
	}
	for _, parent := range class.Extends {
		if constant, ok := resolver.ResolveOwnConstant(parent, constName); ok && constant.Final && constant.Visibility != "private" {
			return constant, true
		}
		if constant, ok := finalConstantInAncestorsSeen(resolver, parent, constName, seen); ok {
			return constant, true
		}
	}
	return ResolvedConstant{}, false
}

func consistentConstructorInAncestors(resolver SymbolResolver, className string) (ResolvedMethod, bool) {
	return consistentConstructorInAncestorsSeen(resolver, className, map[string]struct{}{})
}

func consistentConstructorInAncestorsSeen(resolver SymbolResolver, className string, seen map[string]struct{}) (ResolvedMethod, bool) {
	if resolver == nil {
		return ResolvedMethod{}, false
	}
	key := indexKey(className)
	if _, visited := seen[key]; visited {
		return ResolvedMethod{}, false
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return ResolvedMethod{}, false
	}
	for _, parent := range class.Extends {
		if parentClass, ok := resolveClassView(resolver, parent); ok && parentClass.ConsistentConstructor {
			constructor, ok := resolveOwnMethodView(resolver, parent, "__construct")
			if !ok {
				constructor = ResolvedMethod{Name: "__construct", DeclaringClass: parent, Visibility: "public"}
			}
			constructor.DeclaringClass = parent
			return constructor, true
		}
		if constructor, ok := consistentConstructorInAncestorsSeen(resolver, parent, seen); ok {
			return constructor, true
		}
	}
	return ResolvedMethod{}, false
}

func hasPHPStanConsistentConstructorTag(doc *ast.PHPDocNode) bool {
	return doc != nil && strings.Contains(doc.RawContent, "@phpstan-consistent-constructor")
}

func ownConstructor(resolver SymbolResolver, className string) (ResolvedMethod, bool) {
	if resolver == nil {
		return ResolvedMethod{}, false
	}
	return resolveOwnMethodView(resolver, className, "__construct")
}

func hasPrivateConstructor(resolver SymbolResolver, className string) bool {
	constructor, ok := ownConstructor(resolver, className)
	return ok && constructor.Visibility == "private"
}

func constructorPos(class *ast.ClassNode) ast.Position {
	for _, methodNode := range class.Methods {
		method, ok := methodNode.(*ast.FunctionNode)
		if ok && strings.EqualFold(method.Name, "__construct") {
			return method.GetPos()
		}
	}
	return class.GetPos()
}

func checkConstructorVisibilityCompatibility(filename string, pos ast.Position, className string, required, implemented ResolvedMethod, issues *[]AnalysisIssue) {
	if visibilityRank(implemented.Visibility) < visibilityRank(required.Visibility) {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Constructor %s::__construct() visibility must be at least as visible as %s::__construct().", className, required.DeclaringClass)))
	}
}

func visibilityRank(visibility string) int {
	switch visibility {
	case "private":
		return 1
	case "protected":
		return 2
	default:
		return 3
	}
}

func checkRequiredMethodImplementations(filename, className string, pos ast.Position, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	resolver := ctx.Resolver
	if resolver == nil {
		return
	}
	class, ok := resolveClassView(resolver, className)
	if !ok || class.Kind != "class" {
		return
	}
	required := map[string]ResolvedMethod{}
	// Concrete parent methods can satisfy abstract ancestors. They must
	// never remove a contract introduced by the current class.
	for _, parent := range class.Extends {
		collectUnimplementedParentAbstractMethods(resolver, parent, required)
	}
	for _, iface := range class.Implements {
		collectAbstractMethods(resolver, iface, required)
	}
	for _, method := range required {
		implemented, ok := findConcreteClassMethod(resolver, className, method.Name)
		if !ok {
			*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Class %s must implement method %s().", className, method.Name)))
			continue
		}
		if method.Visibility == "public" && implemented.Visibility != "public" {
			*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Method %s::%s() implementing interface method must be public.", className, method.Name)))
		}
		checkRequiredMethodSignature(filename, pos, className, method, implemented, ctx, issues)
	}
}

func checkRequiredMethodSignature(filename string, pos ast.Position, className string, required, implemented ResolvedMethod, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	if implemented.Declaration.File == filename && implemented.Declaration.Start.Line > 0 {
		pos = implemented.Declaration.Start
	}
	if required.IsStatic != implemented.IsStatic {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Method %s::%s() must preserve the inherited static modifier.", className, implemented.Name)))
	}
	requiredMin, requiredMax, requiredVariadic := parameterBounds(required.Params)
	implementedMin, implementedMax, implementedVariadic := parameterBounds(implemented.Params)
	if implementedMin > requiredMin {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Method %s::%s() requires more required parameters than the inherited method.", className, implemented.Name)))
	}
	if !implementedVariadic && (requiredVariadic || implementedMax < requiredMax) {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Method %s::%s() accepts fewer parameters than the inherited method.", className, implemented.Name)))
	}
	checkRequiredMethodParameters(filename, pos, className, required, implemented, implementedMax, implementedVariadic, ctx, issues)
	checkRequiredMethodReturnType(filename, pos, className, required, implemented, ctx, issues)
}

func checkRequiredMethodParameters(filename string, pos ast.Position, className string, required, implemented ResolvedMethod, implementedMax int, implementedVariadic bool, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for idx, requiredParam := range required.Params {
		// A single variadic parameter can replace several fixed positions.
		// Each remaining input must fit its type, without inheriting its name.
		slot := idx
		if implementedVariadic && idx > implementedMax {
			slot = implementedMax
		}
		if slot >= len(implemented.Params) {
			break
		}
		implementedParam := implemented.Params[slot]
		// Reference mode is checked at the declared slot. Later positions
		// absorbed by the variadic tail contribute only type constraints.
		if slot == idx && requiredParam.IsByRef != implementedParam.IsByRef {
			*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Parameter %d of method %s::%s() must preserve the inherited pass-by-reference mode.", idx+1, className, implemented.Name)))
		}
		if !nativeParameterCompatible(requiredParam.NativeType, implementedParam.NativeType, ctx) {
			*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Parameter %d of method %s::%s() narrows inherited type %s to %s.", idx+1, className, implemented.Name, requiredParam.NativeType, implementedParam.NativeType)))
		}
		if !implementedParam.IsVariadic && requiredParam.Name != "" && implementedParam.Name != "" && requiredParam.Name != implementedParam.Name {
			*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Parameter %d of method %s::%s() is named $%s, expected $%s.", idx+1, className, implemented.Name, implementedParam.Name, requiredParam.Name)))
		}
	}
}

func checkRequiredMethodReturnType(filename string, pos ast.Position, className string, required, implemented ResolvedMethod, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	// An inherited native return type cannot be omitted. PHPDoc alone
	// supplies no native contract, and internal methods may have tentative types.
	if required.NativeReturnType != "" && implemented.NativeReturnType == "" && required.Declaration.File != "" && !strings.HasPrefix(required.Declaration.File, "phpstub:") {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Method %s::%s() omits inherited native return type %s.", className, implemented.Name, required.NativeReturnType)))
	}
	if required.NativeReturnType != "" && implemented.NativeReturnType != "" && !returnTypeCompatible(required.NativeReturnType, implemented.NativeReturnType, ctx) {
		*issues = append(*issues, issue(filename, pos, level0ClassModelCode, fmt.Sprintf("Return type %s of method %s::%s() is not compatible with inherited return type %s.", implemented.NativeReturnType, className, implemented.Name, required.NativeReturnType)))
	}
}

func returnTypeCompatible(required, implemented string, ctx *AnalysisContext) bool {
	if strings.EqualFold(required, implemented) {
		return true
	}
	// Assignment accepts unknown mixed values and widens int to float.
	// A native override must preserve the inherited return guarantee.
	expected, actual := ParseType(required), ParseType(implemented)
	if !expected.hasBuiltin("mixed") && (actual.hasBuiltin("mixed") ||
		actual.hasBuiltin("int") && expected.hasBuiltin("float") && !expected.hasBuiltin("int")) {
		return false
	}
	if actual.hasBuiltin("iterable") && !expected.hasBuiltin("iterable") && !expected.hasBuiltin("mixed") {
		// Both branches of the native iterable alias must fit the return type.
		return expected.AcceptsWithContext(actual.replacingBuiltin("iterable", "array"), nil, ctx) &&
			expected.AcceptsWithContext(actual.replacingBuiltin("iterable", "Traversable"), nil, ctx)
	}
	return expected.AcceptsWithContext(actual, nil, ctx)
}

func collectAbstractMethods(resolver SymbolResolver, className string, out map[string]ResolvedMethod) {
	collectAbstractMethodsSeen(resolver, className, out, map[string]struct{}{})
}

func collectAbstractMethodsSeen(resolver SymbolResolver, className string, out map[string]ResolvedMethod, seen map[string]struct{}) {
	key := indexKey(className)
	if _, visited := seen[key]; visited {
		return
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, className)
	if !ok {
		return
	}
	for _, parent := range class.Extends {
		collectAbstractMethodsSeen(resolver, parent, out, seen)
	}
	for _, iface := range class.Implements {
		collectAbstractMethodsSeen(resolver, iface, out, seen)
	}
	rangeMethodsDeclaredBy(resolver, className, func(method ResolvedMethod) bool {
		if method.Abstract {
			out[asciiLowerIdent(method.Name)] = method
		}
		return true
	})
}

func collectUnimplementedParentAbstractMethods(resolver SymbolResolver, className string, out map[string]ResolvedMethod) {
	collectUnimplementedParentAbstractMethodsSeen(resolver, className, out, map[string]struct{}{})
}

func collectUnimplementedParentAbstractMethodsSeen(resolver SymbolResolver, className string, out map[string]ResolvedMethod, seen map[string]struct{}) {
	key := indexKey(className)
	if _, visited := seen[key]; visited {
		return
	}
	seen[key] = struct{}{}
	class, ok := resolveClassView(resolver, className)
	if !ok || class.Kind != "class" {
		return
	}
	for _, parent := range class.Extends {
		collectUnimplementedParentAbstractMethodsSeen(resolver, parent, out, seen)
	}
	rangeMethodsDeclaredBy(resolver, className, func(method ResolvedMethod) bool {
		key := asciiLowerIdent(method.Name)
		if method.Abstract {
			out[key] = method
		} else {
			delete(out, key)
		}
		return true
	})
}

func findConcreteClassMethod(resolver SymbolResolver, className, methodName string) (ResolvedMethod, bool) {
	if resolver == nil {
		return ResolvedMethod{}, false
	}
	method, ok := resolver.ResolveMethod(className, methodName)
	if !ok || method.Abstract {
		return ResolvedMethod{}, false
	}
	return method, true
}

// PHP method declarations require every inherited input to remain legal.
// Call-site scalar coercions (such as int to float) do not apply here.
// Defer unresolved and context-relative contracts.
func nativeParameterCompatible(required, implemented string, ctx *AnalysisContext) bool {
	if required == "" || implemented == "" || strings.EqualFold(required, implemented) || strings.EqualFold(implemented, "mixed") {
		return true
	}
	input, target := ParseType(required), ParseType(implemented)
	if target.IsEmpty() {
		return true
	}
	for _, branch := range input.alternatives {
		if len(branch) == 1 && branch[0] == "iterable" {
			// Iterable is a union. Each constituent may fit a different
			// target branch, such as array|object.
			if !nativeParameterBranchAccepted([]string{"array"}, ParseType("array"), target, ctx) ||
				!nativeParameterBranchAccepted([]string{"class:traversable"}, ParseType("Traversable"), target, ctx) {
				return false
			}
		} else if !nativeParameterBranchAccepted(branch, input, target, ctx) {
			return false
		}
	}
	return true
}

func nativeParameterBranchAccepted(branch []string, input, target Type, ctx *AnalysisContext) bool {
	for _, alternative := range target.alternatives {
		matches := true
		for _, targetKey := range alternative {
			memberMatches := false
			for _, inputKey := range branch {
				if nativeAtomAccepted(input.atoms[inputKey], target.atoms[targetKey], ctx) {
					memberMatches = true
					break
				}
			}
			if !memberMatches {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func nativeAtomAccepted(input, target typeAtom, ctx *AnalysisContext) bool {
	if input.key == target.key {
		return true
	}
	for _, a := range []typeAtom{input, target} {
		switch strings.ToLower(a.display) {
		case "self", "parent", "static":
			return true
		}
		if a.kind == typeKindClass && (ctx == nil || ctx.Resolver == nil || !ctx.Resolver.ClassExists(a.display)) {
			return true
		}
	}
	switch target.display {
	case "bool":
		return input.display == "true" || input.display == "false"
	case "object":
		return input.kind == typeKindClass
	case "iterable":
		return input.display == "array" || input.kind == typeKindClass && classHierarchyCompatible("Traversable", input.display, nil, ctx)
	}
	return input.kind == typeKindClass && target.kind == typeKindClass && classHierarchyCompatible(target.display, input.display, nil, ctx)
}
