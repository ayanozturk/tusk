package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const reservedClassConstantMessage = "A class constant must not be called 'class'; it is reserved for class name fetching."

// The caller supplies a physical class-like declaration. Trait declarations
// are not visited here: a finding inside a trait belongs to its actual
// consuming contexts, not an unconditional finding at the standalone trait.
func appendClassConstantDeclarationIssues(filename string, owner *syntax.RedNode, issues *[]AnalysisIssue) {
	offset := owner.Offset
	for _, child := range owner.Green.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindMemberList {
			for _, member := range child.Children() {
				if member == nil {
					continue
				}
				if member.Kind() == syntax.KindClassConstDecl {
					decl := syntax.RedNode{File: owner.File, Green: member, Offset: offset}
					appendReservedClassConstantNames(filename, &decl, issues)
				}
				offset += member.Width()
			}
			return
		}
		offset += child.Width()
	}
}

func appendReservedClassConstantNames(filename string, decl *syntax.RedNode, issues *[]AnalysisIssue) {
	offset := decl.Offset
	children := decl.Green.Children()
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
		}
		offset += child.Width()
	}
}
