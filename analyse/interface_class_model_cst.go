package analyse

import (
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// Check constant modifiers before lowering interface members. The named
// declaration scan checks method visibility for valid parsed sources, including
// declarations outside the configured walk. Keep the recovery path for invalid
// sources, where that scan intentionally does not run.
func appendInterfaceClassModelFromCST(filename string, n *syntax.RedNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue, includeMethods bool) {
	name, members := classLikeNameAndMembers(n)
	appendInterfaceCSTParentIssues(filename, n, ft, ctx, issues)
	if name.green == nil || members.green == nil {
		return
	}
	appendInterfaceCSTMemberIssues(filename, n, name, members, ft, issues, includeMethods)
}

func appendInterfaceCSTParentIssues(filename string, n *syntax.RedNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	for _, child := range n.Green.Children() {
		if child == nil || child.Kind() != syntax.KindExtendsClause {
			continue
		}
		// The existing inheritance check needs the AST header span.
		if decl := syntax.LowerInterfaceDeclNode(n, n.File); decl != nil {
			appendInterfaceParentIssues(filename, ft.resolveClassLike(decl.Name), decl, ft, ctx, issues)
		}
	}
}

func appendInterfaceCSTMemberIssues(filename string, n *syntax.RedNode, name, members syntaxChildRef, ft FileTypeContext, issues *[]AnalysisIssue, includeMethods bool) {
	owner := ""
	var attribute syntaxChildRef
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if isInterfaceVisibilityMember(member.Kind(), includeMethods) && hasNonPublicDeclarationVisibility(member) {
			if owner == "" {
				owner = constantOwnerDisplayName(n, name, ft)
			}
			decl := syntax.RedNode{File: n.File, Green: member, Offset: offset}
			appendInterfaceCSTMemberIssue(filename, owner, &decl, attribute, issues)
		}
		// Constants retain their individual item spans; only the malformed
		// method recovery path needs to track preceding attributes.
		if includeMethods {
			attribute = nextDeclarationAttribute(attribute, member, offset)
		}
		offset += member.Width()
	}
}

func isInterfaceVisibilityMember(kind syntax.Kind, includeMethods bool) bool {
	return kind == syntax.KindClassConstDecl || includeMethods && (kind == syntax.KindFunctionDecl || kind == syntax.KindMethodDecl)
}

func appendInterfaceCSTMemberIssue(filename, owner string, decl *syntax.RedNode, attribute syntaxChildRef, issues *[]AnalysisIssue) {
	if decl.Kind() == syntax.KindClassConstDecl {
		for _, item := range syntax.LowerClassConstDeclNode(decl, decl.File) {
			if constant, ok := item.(*ast.ConstantNode); ok {
				appendInterfaceConstantVisibility(filename, owner, constant, issues)
			}
		}
		return
	}
	if method := interfaceMethodName(decl); method != "" {
		finding := declarationIssueSpan(filename, decl, attribute, interfaceMethodVisibilityMessage(owner, method))
		*issues = append(*issues, finding)
	}
}

func hasNonPublicDeclarationVisibility(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.Kind() != syntax.KindModifierList {
			return false
		}
		modifiers := child.Children()
		// Single visibility tokens dominate ordinary public signatures.
		if len(modifiers) == 1 && modifiers[0] != nil {
			kind := modifiers[0].TokenType()
			return kind == token.T_PRIVATE || kind == token.T_PROTECTED
		}
		return hasNonPublicReadVisibility(modifiers)
	}
	return false
}

func hasNonPublicReadVisibility(modifiers []*syntax.GreenNode) bool {
	for i := 0; i < len(modifiers); i++ {
		modifier := modifiers[i]
		if modifier == nil || !isVisibilityModifier(modifier.TokenType()) {
			continue
		}
		// Read visibility is distinct from an asymmetric setter modifier.
		if len(modifiers) > 3 && isSetterVisibility(modifiers, i) {
			i += 3
			continue
		}
		return modifier.TokenType() != token.T_PUBLIC
	}
	return false
}

func interfaceMethodName(n *syntax.RedNode) string {
	offset := n.Offset
	for _, child := range n.Green.Children() {
		if child == nil {
			continue
		}
		if syntax.IsNameKind(child.Kind()) {
			name := syntax.RedNode{File: n.File, Green: child, Offset: offset}
			return syntax.NameText(&name)
		}
		offset += child.Width()
	}
	return ""
}
