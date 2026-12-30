package analyse

import (
	"bytes"

	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// A second variable token is necessary for any repeated parameter. Stop
// immediately on the common positive prefix instead of counting the file.
func hasRepeatedParameterCandidate(source []byte) bool {
	first := bytes.IndexByte(source, '$')
	return first >= 0 && bytes.IndexByte(source[first+1:], '$') >= 0
}

type declarationChecks struct {
	cases, parameters, properties, abstractPrivate, duplicates, captures bool
}

func appendRedefinedParameterIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if !validDeclarationSource(res) || !hasRepeatedParameterCandidate(res.File.Source) {
		return
	}
	appendScopedDeclarationChecks(filename, res, declarationChecks{parameters: true}, issues)
}

func validDeclarationSource(res *syntax.ParseResult) bool {
	return res != nil && res.File != nil && res.File.Green != nil && len(res.Diagnostics) == 0
}

// One scoped traversal preserves both independent named declarations and
// directly reachable expression declarations. The prior separate named
// namespace walk is no longer repeated on the production path.
func appendScopedDeclarationIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if !validDeclarationSource(res) {
		return
	}
	source := res.File.Source
	isInterface := projectionHasSpelling(source, "interface")
	flags := declarationChecks{
		cases:           projectionHasSpelling(source, "case"),
		parameters:      hasRepeatedParameterCandidate(source),
		properties:      isInterface && bytes.IndexByte(source, '$') >= 0,
		abstractPrivate: projectionHasSpelling(source, "abstract") && projectionHasSpelling(source, "private"),
		duplicates:      isInterface || projectionHasSpelling(source, "class") || projectionHasSpelling(source, "enum"),
		captures:        projectionHasSpelling(source, "function") && projectionHasSpelling(source, "use") && bytes.IndexByte(source, '$') >= 0,
	}
	if flags != (declarationChecks{}) {
		appendScopedDeclarationChecks(filename, res, flags, issues)
	}
}

type scopedDeclarationCheck struct {
	filename string
	file     *syntax.File
	flags    declarationChecks
	issues   *[]AnalysisIssue
}

func appendScopedDeclarationChecks(filename string, res *syntax.ParseResult, flags declarationChecks, issues *[]AnalysisIssue) {
	c := scopedDeclarationCheck{filename, res.File, flags, issues}
	walker := declarationScopeWalker{file: res.File, trackNamespace: flags.abstractPrivate || flags.duplicates, visit: c.visit}
	walker.walk(res.File.Green, 0, syntaxChildRef{}, declarationScope{reachable: true})
}
func (c scopedDeclarationCheck) visit(g *syntax.GreenNode, offset int, attribute syntaxChildRef, scope declarationScope) {
	decl := syntax.RedNode{File: c.file, Green: g, Offset: offset}
	switch g.Kind() {
	case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindAnonymousClass, syntax.KindEnumDecl:
		c.classLike(&decl, scope.namespace)
	case syntax.KindFunctionDecl, syntax.KindMethodDecl, syntax.KindClosureExpr, syntax.KindArrowFunctionExpr, syntax.KindPropertyHook:
		c.functionLike(&decl, attribute)
	}
}
func (c scopedDeclarationCheck) classLike(decl *syntax.RedNode, namespace string) {
	if c.flags.cases && decl.Kind() != syntax.KindEnumDecl {
		appendOutsideEnumMemberCases(c.filename, decl, c.issues)
	}
	if c.flags.properties && decl.Kind() == syntax.KindInterfaceDecl {
		appendInterfacePropertyIssues(c.filename, decl, c.issues)
	}
	if decl.Kind() == syntax.KindAnonymousClass {
		return
	}
	if c.flags.abstractPrivate {
		appendAbstractPrivateClassMethods(c.filename, decl, FileTypeContext{Namespace: namespace}, c.issues)
	}
	if c.flags.duplicates {
		appendDuplicateNamedMembers(c.filename, decl, namespace, c.issues)
	}
}
func (c scopedDeclarationCheck) functionLike(decl *syntax.RedNode, attribute syntaxChildRef) {
	if c.flags.parameters {
		appendRedefinedParameterDeclaration(c.filename, decl, attribute, c.issues)
	}
	if c.flags.captures && decl.Kind() == syntax.KindClosureExpr {
		appendInvalidClosureCaptures(c.filename, decl, c.issues)
	}
}

// Most signatures have only a handful of arguments. Keep their distinct names
// in a fixed stack array; allocate a map only for unusually wide signatures.
type parameterNameSet struct {
	small [8]string
	used  int
	wide  map[string]struct{}
}

func (s *parameterNameSet) repeated(name string) bool {
	if s.wide != nil {
		_, duplicate := s.wide[name]
		s.wide[name] = struct{}{}
		return duplicate
	}
	for i := 0; i < s.used; i++ {
		if s.small[i] == name {
			return true
		}
	}
	if s.used < len(s.small) {
		s.small[s.used] = name
		s.used++
		return false
	}
	s.wide = make(map[string]struct{}, len(s.small)+1)
	for _, previous := range s.small {
		s.wide[previous] = struct{}{}
	}
	s.wide[name] = struct{}{}
	return false
}

func appendRedefinedParameterDeclaration(filename string, decl *syntax.RedNode, attribute syntaxChildRef, issues *[]AnalysisIssue) {
	for _, child := range decl.Green.Children() {
		if child != nil && child.Kind() == syntax.KindParamList {
			appendRepeatedParameterNames(filename, decl, attribute, child.Children(), issues)
			return
		}
	}
}

func appendRepeatedParameterNames(filename string, decl *syntax.RedNode, attribute syntaxChildRef, params []*syntax.GreenNode, issues *[]AnalysisIssue) {
	var names parameterNameSet
	var finding AnalysisIssue
	for _, param := range params {
		if param == nil || param.Kind() != syntax.KindParam {
			continue
		}
		name := parameterDeclarationName(param)
		if name == "" || !names.repeated(name) {
			continue
		}
		if finding.Filename == "" {
			finding = declarationIssueSpan(filename, decl, attribute, "")
			finding.Code = level0LanguageCode
		}
		finding.Message = "Redefinition of parameter $" + name + "."
		*issues = append(*issues, finding)
	}
}

// Defaults, attributes and capture lists are not parameter name tokens.
func parameterDeclarationName(param *syntax.GreenNode) string {
	for _, child := range param.Children() {
		if child != nil && child.TokenType() == token.T_VARIABLE {
			return syntax.VariableName(&syntax.RedNode{Green: child})
		}
	}
	return ""
}
