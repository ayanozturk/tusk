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

func appendRedefinedParameterIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 || !hasRepeatedParameterCandidate(res.File.Source) {
		return
	}
	appendScopedDeclarationChecks(filename, res, false, true, false, issues)
}

// Declaration checks share the traversal in production; avoid repeatedly
// walking a source containing enum cases, parameter lists and interface properties.
func appendScopedDeclarationIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 {
		return
	}
	cases := projectionHasSpelling(res.File.Source, "case")
	parameters := hasRepeatedParameterCandidate(res.File.Source)
	properties := projectionHasSpelling(res.File.Source, "interface") && bytes.IndexByte(res.File.Source, '$') >= 0
	if cases || parameters || properties {
		appendScopedDeclarationChecks(filename, res, cases, parameters, properties, issues)
	}
}

func appendScopedDeclarationChecks(filename string, res *syntax.ParseResult, cases, parameters, properties bool, issues *[]AnalysisIssue) {
	walker := declarationScopeWalker{visit: func(g *syntax.GreenNode, offset int, attribute syntaxChildRef) {
		switch g.Kind() {
		case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindAnonymousClass:
			if cases {
				owner := syntax.RedNode{File: res.File, Green: g, Offset: offset}
				appendOutsideEnumMemberCases(filename, &owner, issues)
			}
			if properties && g.Kind() == syntax.KindInterfaceDecl {
				owner := syntax.RedNode{File: res.File, Green: g, Offset: offset}
				appendInterfacePropertyIssues(filename, &owner, issues)
			}
		case syntax.KindFunctionDecl, syntax.KindMethodDecl, syntax.KindClosureExpr, syntax.KindArrowFunctionExpr, syntax.KindPropertyHook:
			if parameters {
				decl := syntax.RedNode{File: res.File, Green: g, Offset: offset}
				appendRedefinedParameterDeclaration(filename, &decl, attribute, issues)
			}
		}
	}}
	walker.walk(res.File.Green, 0, syntaxChildRef{}, declarationScope{reachable: true})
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
