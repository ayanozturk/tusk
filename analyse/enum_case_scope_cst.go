package analyse

import "github.com/ayanozturk/tusk/syntax"

const enumCaseOutsideMessage = "Enum case can only be used in enums."

func appendEnumCaseScopeIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 || !projectionHasSpelling(res.File.Source, "case") {
		return
	}
	walker := declarationScopeWalker{visit: func(g *syntax.GreenNode, offset int, _ syntaxChildRef) {
		switch g.Kind() {
		case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindAnonymousClass:
			owner := syntax.RedNode{File: res.File, Green: g, Offset: offset}
			appendOutsideEnumMemberCases(filename, &owner, issues)
		}
	}}
	walker.walk(res.File.Green, 0, syntaxChildRef{}, declarationScope{reachable: true})
}

// The parser retains enum cases even in non-enum member lists. Do not
// lower or scan method bodies to discover the owner's direct members.
func appendOutsideEnumMemberCases(filename string, owner *syntax.RedNode, issues *[]AnalysisIssue) {
	_, members := classLikeNameAndMembers(owner)
	if members.green == nil {
		return
	}
	var attribute syntaxChildRef
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if member.Kind() == syntax.KindEnumCase {
			decl := syntax.RedNode{File: owner.File, Green: member, Offset: offset}
			*issues = append(*issues, declarationIssueSpan(filename, &decl, attribute, enumCaseOutsideMessage))
		}
		attribute = nextDeclarationAttribute(attribute, member, offset)
		offset += member.Width()
	}
}
