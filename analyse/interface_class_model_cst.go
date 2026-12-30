package analyse

import (
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// Check declaration modifiers before lowering interface members: public methods
// don't need AST signatures for this class-model check. Type-reference checks
// still lower the signatures independently through their existing memo path.
func appendInterfaceClassModelFromCST(filename string, n *syntax.RedNode, ft FileTypeContext, ctx *AnalysisContext, issues *[]AnalysisIssue) {
	var name, members syntaxChildRef
	off := n.Offset
	for _, g := range n.Green.Children() {
		if g == nil {
			continue
		}
		switch {
		case syntax.IsNameKind(g.Kind()) && name.green == nil:
			name = syntaxChildRef{green: g, offset: off}
		case g.Kind() == syntax.KindMemberList:
			members = syntaxChildRef{green: g, offset: off}
		case g.Kind() == syntax.KindExtendsClause:
			// The pre-existing inheritance check also needs the exact
			// AST header span. Preserve it for interfaces with parents.
			if decl := syntax.LowerInterfaceDeclNode(n, n.File); decl != nil {
				appendInterfaceParentIssues(filename, ft.resolveClassLike(decl.Name), decl, ft, ctx, issues)
			}
		}
		off += g.Width()
	}
	if name.green == nil || members.green == nil {
		return
	}
	owner := ""
	var attribute syntaxChildRef
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		start := offset
		offset += member.Width()
		switch member.Kind() {
		case syntax.KindAttributeList:
			if attribute.green == nil {
				attribute = syntaxChildRef{green: member, offset: start}
			}
			continue
		case syntax.KindFunctionDecl, syntax.KindMethodDecl, syntax.KindClassConstDecl:
			if hasNonPublicDeclarationVisibility(member) {
				if owner == "" {
					id := syntax.RedNode{File: n.File, Green: name.green, Offset: name.offset}
					owner = ft.resolveClassLike(syntax.NameText(&id))
				}
				decl := syntax.RedNode{File: n.File, Green: member, Offset: start}
				if member.Kind() == syntax.KindClassConstDecl {
					for _, c := range syntax.LowerClassConstDeclNode(&decl, n.File) {
						if constant, ok := c.(*ast.ConstantNode); ok {
							appendInterfaceConstantVisibility(filename, owner, constant, issues)
						}
					}
				} else if method := interfaceMethodName(&decl); method != "" {
					finding := issueSpanRed(filename, &decl, level0ClassModelCode, interfaceMethodVisibilityMessage(owner, method))
					if attribute.green != nil {
						head := syntax.RedNode{File: n.File, Green: attribute.green, Offset: attribute.offset}
						pos := head.Pos()
						finding.Line, finding.Column = pos.Line, pos.Column
					}
					*issues = append(*issues, finding)
				}
			}
		}
		attribute = syntaxChildRef{}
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
		for i := 0; i < len(modifiers); i++ {
			modifier := modifiers[i]
			if modifier == nil {
				continue
			}
			kind := modifier.TokenType()
			if kind != token.T_PRIVATE && kind != token.T_PROTECTED && kind != token.T_PUBLIC {
				continue
			}
			// Read visibility is distinct from the asymmetric setter
			// modifier, even in recovered declarations.
			if i+3 < len(modifiers) && modifiers[i+1].TokenType() == token.T_LPAREN && modifiers[i+3].TokenType() == token.T_RPAREN {
				if t, ok := modifiers[i+2].Token(); ok && t.Literal == "set" {
					i += 3
					continue
				}
			}
			return kind != token.T_PUBLIC
		}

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
