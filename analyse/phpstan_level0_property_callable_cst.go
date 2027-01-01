package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// The parser canonically tokenizes callable (including mixed case) as
// T_CALLABLE. Only a primitive or a direct nullable/union arm represents
// the native type: do not search named types, intersections or signatures.
func directNativeCallableType(g *syntax.GreenNode) bool {
	children := g.Children()
	switch g.Kind() {
	case syntax.KindPrimitiveType:
		return len(children) == 1 && children[0].TokenType() == token.T_CALLABLE
	case syntax.KindNullableType, syntax.KindUnionType:
		for _, child := range children {
			if child != nil && child.Kind() == syntax.KindPrimitiveType && directNativeCallableType(child) {
				return true
			}
		}
	}
	return false
}

func declarationHasNativeCallable(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child != nil && syntax.IsTypeKind(child.Kind()) {
			return directNativeCallableType(child)
		}
	}
	return false
}

func appendPropertyCallableTypeIssueFromCST(filename string, propDecl *syntax.RedNode, issues *[]AnalysisIssue) {
	if propDecl.Kind() != syntax.KindPropertyDecl || !declarationHasNativeCallable(propDecl.Green) {
		return
	}
	// A property's report starts at its physical item, even for a single
	// item. This excludes declaration modifiers and attached trivia.
	propDecl.ForEachChildDesc(func(g *syntax.GreenNode, offset int) bool {
		if g.TokenType() == token.T_VARIABLE && g.Kind() == syntax.KindToken {
			v := syntax.RedNode{File: propDecl.File, Green: g, Offset: offset}
			*issues = append(*issues, issueSpanRed(filename, &v, level0PropertyCallableTypeCode,
				callablePropertyMessage(syntax.VariableName(&v))))
		}
		return true
	})
}

func appendPromotedParamCallableTypeIssueFromCST(filename string, param *syntax.RedNode, issues *[]AnalysisIssue) {
	if param.Kind() != syntax.KindParam || !syntax.ParamIsPromoted(param) || !declarationHasNativeCallable(param.Green) {
		return
	}
	// The promoted property's reference location is the parameter start,
	// not the variable item as it is for an ordinary property.
	name := syntax.VariableName(syntax.ParamVariable(param))
	*issues = append(*issues, issueSpanRed(filename, param, level0PropertyCallableTypeCode, callablePropertyMessage(name)))
}

func callablePropertyMessage(name string) string {
	return "Property $" + name + " cannot have callable in its type declaration."
}
