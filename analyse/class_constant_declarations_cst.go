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
	name, members := classLikeNameAndMembers(owner)
	if members.green == nil {
		return
	}
	appendClassConstantMemberIssues(filename, owner, name, members, ft, issues)
}

func classLikeNameAndMembers(owner *syntax.RedNode) (name, members syntaxChildRef) {
	offset := owner.Offset
	for _, child := range owner.Green.Children() {
		if child == nil {
			continue
		}
		if syntax.IsNameKind(child.Kind()) && name.green == nil {
			name = syntaxChildRef{green: child, offset: offset}
		}
		if child.Kind() == syntax.KindMemberList {
			return name, syntaxChildRef{green: child, offset: offset}
		}
		offset += child.Width()
	}
	return name, members
}

func appendClassConstantMemberIssues(filename string, owner *syntax.RedNode, name, members syntaxChildRef, ft FileTypeContext, issues *[]AnalysisIssue) {
	var attribute syntaxChildRef
	displayName := ""
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if member.Kind() == syntax.KindClassConstDecl {
			decl := syntax.RedNode{File: owner.File, Green: member, Offset: offset}
			finalPrivate := owner.Kind() != syntax.KindAnonymousClass && classConstantIsFinalPrivate(member)
			if finalPrivate && displayName == "" {
				displayName = constantOwnerDisplayName(owner, name, ft)
			}
			appendClassConstantNames(filename, &decl, attribute, finalPrivate, displayName, issues)
		}
		attribute = nextDeclarationAttribute(attribute, member, offset)
		offset += member.Width()
	}
}

// Attributes are siblings of the declaration; retain the first contiguous
// group until a non-attribute member consumes it.
func nextDeclarationAttribute(attribute syntaxChildRef, member *syntax.GreenNode, offset int) syntaxChildRef {
	if member.Kind() != syntax.KindAttributeList {
		return syntaxChildRef{}
	}
	if attribute.green == nil {
		return syntaxChildRef{green: member, offset: offset}
	}
	return attribute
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
		switch kind := mods[i].TokenType(); kind {
		case token.T_FINAL:
			final = true
		case token.T_PRIVATE, token.T_PROTECTED, token.T_PUBLIC:
			if len(mods) > 3 && isSetterVisibility(mods, i) {
				i += 3
				continue
			}
			if visibility == 0 {
				visibility = kind
			}
		}
	}
	return final && visibility == token.T_PRIVATE
}

func isVisibilityModifier(kind token.TokenType) bool {
	return kind == token.T_PRIVATE || kind == token.T_PROTECTED || kind == token.T_PUBLIC
}

func isSetterVisibility(mods []*syntax.GreenNode, i int) bool {
	if i+3 >= len(mods) || mods[i+1].TokenType() != token.T_LPAREN || mods[i+3].TokenType() != token.T_RPAREN {
		return false
	}
	part, ok := mods[i+2].Token()
	return ok && part.Literal == "set"
}

func appendClassConstantNames(filename string, decl *syntax.RedNode, attribute syntaxChildRef, finalPrivate bool, owner string, issues *[]AnalysisIssue) {
	offset := decl.Offset
	children := decl.Green.Children()
	reportFinalPrivate := finalPrivate && owner != ""
	var declarationSpan AnalysisIssue
	if reportFinalPrivate {
		declarationSpan = declarationIssueSpan(filename, decl, attribute, "")
	}
	for i, child := range children {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindUnqualifiedName && i+1 < len(children) && children[i+1].TokenType() == token.T_ASSIGN {
			parts := child.Children()
			reserved := len(parts) == 1 && parts[0].TokenType() == token.T_CLASS
			if reserved || reportFinalPrivate {
				appendClassConstantNameIssue(filename, decl.File, child, offset, reserved, reportFinalPrivate, owner, declarationSpan, issues)
			}
		}
		offset += child.Width()
	}
}

func declarationIssueSpan(filename string, decl *syntax.RedNode, attribute syntaxChildRef, message string) AnalysisIssue {
	finding := issueSpanRed(filename, decl, level0ClassModelCode, message)
	if attribute.green != nil {
		head := syntax.RedNode{File: decl.File, Green: attribute.green, Offset: attribute.offset}
		pos := head.Pos()
		finding.Line, finding.Column = pos.Line, pos.Column
	}
	return finding
}

// Only actual findings enter this helper. The common declaration path does
// not build a red view, decode constant names or call the reporting helper.
func appendClassConstantNameIssue(filename string, file *syntax.File, child *syntax.GreenNode, offset int, reserved, reportFinalPrivate bool, owner string, declarationSpan AnalysisIssue, issues *[]AnalysisIssue) {
	name := syntax.RedNode{File: file, Green: child, Offset: offset}
	if reserved {
		*issues = append(*issues, issueSpanRed(filename, &name, level0ClassModelCode, reservedClassConstantMessage))
	}
	if reportFinalPrivate {
		finding := declarationSpan
		finding.Message = finalPrivateConstantMessage(owner, syntax.NameText(&name))
		*issues = append(*issues, finding)
	}
}
