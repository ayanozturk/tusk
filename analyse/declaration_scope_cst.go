package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// declarationScopeWalker visits independent named declarations even after a
// return, as the reference does. Expression declarations are limited to
// directly reachable, simple statement paths; uncertain control flow is not
// diagnosed. Trait consumer expansion is intentionally outside this slice.
type declarationScopeWalker struct {
	visit func(g *syntax.GreenNode, offset int, attribute syntaxChildRef)
}

type declarationScope struct {
	reachable bool
	inClass   bool
}

func (w declarationScopeWalker) walk(g *syntax.GreenNode, offset int, attribute syntaxChildRef, scope declarationScope) {
	switch g.Kind() {
	case syntax.KindTraitDecl:
		return
	case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindEnumDecl:
		// Named class declarations inside class/trait methods may be
		// rejected by the reference. Do not infer their diagnostics.
		if scope.inClass {
			return
		}
		w.visit(g, offset, attribute)
		w.children(g, offset, declarationScope{reachable: true, inClass: true})
	case syntax.KindFunctionDecl, syntax.KindMethodDecl, syntax.KindPropertyHook:
		w.visit(g, offset, attribute)
		scope.reachable = true
		w.children(g, offset, scope)
	case syntax.KindAnonymousClass, syntax.KindClosureExpr, syntax.KindArrowFunctionExpr:
		if !scope.reachable {
			return
		}
		w.visit(g, offset, attribute)
		if g.Kind() == syntax.KindAnonymousClass {
			scope.inClass = true
		}
		w.children(g, offset, scope)
	case syntax.KindFile, syntax.KindNamespaceDecl, syntax.KindStatementList:
		w.statements(g, offset, scope)
	default:
		scope.reachable = scope.reachable && declarationExpressionContainer(g)
		w.children(g, offset, scope)
	}
}

func (w declarationScopeWalker) children(g *syntax.GreenNode, offset int, scope declarationScope) {
	var attribute syntaxChildRef
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if !child.IsToken() && child.Kind() != syntax.KindAttributeList {
			w.walk(child, offset, attribute, scope)
		}
		attribute = nextDeclarationAttribute(attribute, child, offset)
		offset += child.Width()
	}
}

func (w declarationScopeWalker) statements(g *syntax.GreenNode, offset int, scope declarationScope) {
	var attribute syntaxChildRef
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if !child.IsToken() && child.Kind() != syntax.KindAttributeList {
			w.walk(child, offset, attribute, scope)
			if declarationScopeBoundary(child) {
				scope.reachable = false
			}
		}
		attribute = nextDeclarationAttribute(attribute, child, offset)
		offset += child.Width()
	}
}

// Only these containers have a directly evaluated child expression in the
// audited subset. Named declarations are still discovered in other children.
func declarationExpressionContainer(g *syntax.GreenNode) bool {
	switch g.Kind() {
	case syntax.KindMemberList, syntax.KindPropertyHookList, syntax.KindExpressionStmt,
		syntax.KindParenExpr, syntax.KindNewExpr, syntax.KindReturnStmt, syntax.KindThrowStmt:
		return true
	case syntax.KindAssignExpr:
		return plainDeclarationAssignment(g)
	}
	return false
}

func plainDeclarationAssignment(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child != nil && child.IsToken() && child.TokenType() == token.T_ASSIGN {
			return true
		}
	}
	return false
}

func declarationScopeBoundary(g *syntax.GreenNode) bool {
	switch g.Kind() {
	case syntax.KindReturnStmt, syntax.KindThrowStmt, syntax.KindGotoStmt, syntax.KindBreakStmt,
		syntax.KindContinueStmt, syntax.KindIfStmt, syntax.KindSwitchStmt, syntax.KindWhileStmt,
		syntax.KindDoWhileStmt, syntax.KindForStmt, syntax.KindForeachStmt, syntax.KindTryStmt:
		return true
	case syntax.KindExpressionStmt:
		return !simpleDeclarationContinuation(g)
	}
	return false
}

func simpleDeclarationContinuation(g *syntax.GreenNode) bool {
	switch g.Kind() {
	case syntax.KindAssignExpr:
		if !plainDeclarationAssignment(g) {
			return false
		}
		return simpleDeclarationChildren(g)
	case syntax.KindExpressionStmt, syntax.KindParenExpr:
		return simpleDeclarationChildren(g)
	case syntax.KindLiteralExpr, syntax.KindVariableExpr, syntax.KindClosureExpr, syntax.KindArrowFunctionExpr:
		return true
	}
	return false
}

func simpleDeclarationChildren(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child != nil && !child.IsToken() && !simpleDeclarationContinuation(child) {
			return false
		}
	}
	return true
}
