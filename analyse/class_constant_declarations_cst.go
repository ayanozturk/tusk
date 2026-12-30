package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const reservedClassConstantMessage = "A class constant must not be called 'class'; it is reserved for class name fetching."
const finalPrivateConstantSuffix = "() cannot be final as it is never overridden by other classes."

func finalPrivateConstantMessage(owner, name string) string {
	return "Private constant " + owner + "::" + name + finalPrivateConstantSuffix
}

// The caller supplies a physical class-like declaration. Trait declarations
// are not visited here: a finding inside a trait belongs to its actual
// consuming contexts, not an unconditional finding at the standalone trait.
func appendClassConstantDeclarationIssues(filename string, owner *syntax.RedNode, ft FileTypeContext, issues *[]AnalysisIssue) {
	offset := owner.Offset
	var ownerName syntaxChildRef
	displayName := ""
	for _, child := range owner.Green.Children() {
		if child == nil {
			continue
		}
		if syntax.IsNameKind(child.Kind()) && ownerName.green == nil {
			ownerName = syntaxChildRef{green: child, offset: offset}
		}
		if child.Kind() == syntax.KindMemberList {
			var attribute syntaxChildRef
			for _, member := range child.Children() {
				if member == nil {
					continue
				}
				if member.Kind() == syntax.KindClassConstDecl {
					decl := syntax.RedNode{File: owner.File, Green: member, Offset: offset}
					finalPrivate := owner.Kind() != syntax.KindAnonymousClass && classConstantIsFinalPrivate(member)
					if finalPrivate && displayName == "" {
						displayName = constantOwnerDisplayName(owner, ownerName, ft)
					}
					appendClassConstantNames(filename, &decl, attribute, finalPrivate, displayName, issues)
				}
				if member.Kind() == syntax.KindAttributeList {
					if attribute.green == nil {
						attribute = syntaxChildRef{green: member, offset: offset}
					}
				} else {
					attribute = syntaxChildRef{}
				}
				offset += member.Width()
			}
			return
		}
		offset += child.Width()
	}
}

func constantOwnerDisplayName(owner *syntax.RedNode, name syntaxChildRef, ft FileTypeContext) string {
	if name.green == nil {
		return ""
	}
	id := syntax.RedNode{File: owner.File, Green: name.green, Offset: name.offset}
	return ft.resolveClassLike(syntax.NameText(&id))
}

// Only explicit final/private declarations qualify. A non-final declaration or
// one with the default public visibility does not need its names decoded here.
func classConstantIsFinalPrivate(decl *syntax.GreenNode) bool {
	kids := decl.Children()
	if len(kids) == 0 || kids[0].Kind() != syntax.KindModifierList {
		return false
	}
	var final bool
	var visibility token.TokenType
	mods := kids[0].Children()
	for i := 0; i < len(mods); i++ {
		kind := mods[i].TokenType()
		switch kind {
		case token.T_FINAL:
			final = true
		case token.T_PRIVATE, token.T_PROTECTED, token.T_PUBLIC:
			if i+3 < len(mods) && mods[i+1].TokenType() == token.T_LPAREN && mods[i+3].TokenType() == token.T_RPAREN {
				if part, ok := mods[i+2].Token(); ok && part.Literal == "set" {
					i += 3
					continue
				}
			}
			if visibility == 0 {
				visibility = kind
			}
		}
	}
	return final && visibility == token.T_PRIVATE
}

func appendClassConstantNames(filename string, decl *syntax.RedNode, attribute syntaxChildRef, finalPrivate bool, owner string, issues *[]AnalysisIssue) {
	offset := decl.Offset
	children := decl.Green.Children()
	var declarationSpan AnalysisIssue
	if finalPrivate && owner != "" {
		declarationSpan = issueSpanRed(filename, decl, level0ClassModelCode, "")
		if attribute.green != nil {
			head := syntax.RedNode{File: decl.File, Green: attribute.green, Offset: attribute.offset}
			pos := head.Pos()
			declarationSpan.Line, declarationSpan.Column = pos.Line, pos.Column
		}
	}
	for i, child := range children {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindUnqualifiedName && i+1 < len(children) &&
			children[i+1].TokenType() == token.T_ASSIGN {
			parts := child.Children()
			// The lexer keeps the original spelling but gives every case
			// variant the same keyword kind. No decoding or allocation is
			// required for ordinary names or values.
			if len(parts) == 1 && parts[0].TokenType() == token.T_CLASS {
				name := syntax.RedNode{File: decl.File, Green: child, Offset: offset}
				*issues = append(*issues, issueSpanRed(filename, &name, level0ClassModelCode, reservedClassConstantMessage))
			}
			if finalPrivate && owner != "" {
				name := syntax.RedNode{File: decl.File, Green: child, Offset: offset}
				finding := declarationSpan
				finding.Message = finalPrivateConstantMessage(owner, syntax.NameText(&name))
				*issues = append(*issues, finding)
			}
		}
		offset += child.Width()
	}
}
