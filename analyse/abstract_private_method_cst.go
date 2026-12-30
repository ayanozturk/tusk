package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

func abstractPrivateMethodMessage(owner, method string) string {
	return "Private method " + owner + "::" + method + "() cannot be abstract."
}

type methodDeclarationAccess struct {
	visibility token.TokenType
	abstract   bool
}

func (a methodDeclarationAccess) abstractPrivate() bool {
	return a.visibility == token.T_PRIVATE && a.abstract
}

// The common public/protected declaration path can return immediately; only
// explicit private declarations need to retain a later abstract modifier.
func readMethodDeclarationAccess(g *syntax.GreenNode) methodDeclarationAccess {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindModifierList {
			return readMethodModifierList(child.Children())
		}
		break
	}
	return methodDeclarationAccess{}
}

func readMethodModifierList(modifiers []*syntax.GreenNode) methodDeclarationAccess {
	var out methodDeclarationAccess
	for i := 0; i < len(modifiers); i++ {
		modifier := modifiers[i]
		if modifier == nil {
			continue
		}
		kind := modifier.TokenType()
		switch {
		case kind == token.T_ABSTRACT:
			out.abstract = true
		case !isVisibilityModifier(kind):
		case isSetterVisibility(modifiers, i):
			i += 3
		case out.visibility == 0:
			out.visibility = kind
			if kind != token.T_PRIVATE || out.abstract {
				return out
			}
		}
	}
	return out
}

func classDeclarationIsAbstract(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.Kind() != syntax.KindModifierList {
			return false
		}
		for _, modifier := range child.Children() {
			if modifier != nil && modifier.TokenType() == token.T_ABSTRACT {
				return true
			}
		}
		return false
	}
	return false
}

// The configured AST-compatible walker omits named declarations inside a
// function or control-flow body. The stock declaration rule visits them,
// including file-level declarations after return. A conservative spelling
// prefilter leaves files without both modifiers on the zero-work path.
func appendNamedDeclarationIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 {
		return
	}
	abstractPrivate := projectionHasSpelling(res.File.Source, "abstract") && projectionHasSpelling(res.File.Source, "private")
	duplicates := projectionHasSpelling(res.File.Source, "class") || projectionHasSpelling(res.File.Source, "interface") || projectionHasSpelling(res.File.Source, "enum")
	if !abstractPrivate && !duplicates {
		return
	}
	check := namedDeclarationCheck{filename: filename, file: res.File, issues: issues, abstractPrivate: abstractPrivate, duplicates: duplicates}
	check.walk(res.File.Green, 0, "")
}

type namedDeclarationCheck struct {
	filename                    string
	file                        *syntax.File
	issues                      *[]AnalysisIssue
	abstractPrivate, duplicates bool
}

func (c namedDeclarationCheck) walk(g *syntax.GreenNode, offset int, namespace string) {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		start := offset
		offset += child.Width()
		switch child.Kind() {
		case syntax.KindNamespaceDecl:
			namespace = c.walkNamespace(child, start, namespace)
		case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindEnumDecl:
			c.checkNamedMemberDeclarations(child, start, namespace)
		case syntax.KindTraitDecl, syntax.KindAnonymousClass:
			// Traits are excluded by the rule. Named class declarations
			// nested inside class/trait methods are not analyzable by the
			// pinned reference; do not manufacture extra findings.
		default:
			if !child.IsToken() {
				c.walk(child, start, namespace)
			}
		}
	}
}

func (c namedDeclarationCheck) walkNamespace(g *syntax.GreenNode, offset int, namespace string) string {
	decl := syntax.RedNode{File: c.file, Green: g, Offset: offset}
	name := syntaxNamespaceDeclName(&decl)
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindStatementList {
			c.walk(child, offset, name)
			return namespace
		}
		offset += child.Width()
	}
	return name
}

// Named abstract classes and interfaces qualify; an explicit abstract
// modifier and private read visibility are required on the actual method.
func appendAbstractPrivateClassMethods(filename string, owner *syntax.RedNode, ft FileTypeContext, issues *[]AnalysisIssue) {
	if owner.Kind() != syntax.KindInterfaceDecl && (owner.Kind() != syntax.KindClassDecl || !classDeclarationIsAbstract(owner.Green)) {
		return
	}
	name, members := classLikeNameAndMembers(owner)
	if name.green == nil || members.green == nil {
		return
	}
	appendAbstractPrivateMemberIssues(filename, owner, name, members, ft, issues)
}

func appendAbstractPrivateMemberIssues(filename string, owner *syntax.RedNode, name, members syntaxChildRef, ft FileTypeContext, issues *[]AnalysisIssue) {
	var attribute syntaxChildRef
	displayName := ""
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if isAbstractPrivateMethod(member) {
			if displayName == "" {
				displayName = constantOwnerDisplayName(owner, name, ft)
			}
			decl := syntax.RedNode{File: owner.File, Green: member, Offset: offset}
			if method := interfaceMethodName(&decl); method != "" {
				*issues = append(*issues, declarationIssueSpan(filename, &decl, attribute, abstractPrivateMethodMessage(displayName, method)))
			}
		}
		attribute = nextDeclarationAttribute(attribute, member, offset)
		offset += member.Width()
	}
}

func isAbstractPrivateMethod(member *syntax.GreenNode) bool {
	return (member.Kind() == syntax.KindFunctionDecl || member.Kind() == syntax.KindMethodDecl) && readMethodDeclarationAccess(member).abstractPrivate()
}

func (c namedDeclarationCheck) checkNamedMemberDeclarations(g *syntax.GreenNode, start int, namespace string) {
	owner := syntax.RedNode{File: c.file, Green: g, Offset: start}
	if c.abstractPrivate {
		appendAbstractPrivateClassMethods(c.filename, &owner, FileTypeContext{Namespace: namespace}, c.issues)
	}
	if c.duplicates {
		appendDuplicateNamedMembers(c.filename, &owner, namespace, c.issues)
	}
}
