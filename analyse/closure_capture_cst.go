package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const closureCaptureThis = "Cannot use $this as lexical variable."

func closureCaptureGlobal(name string) string {
	return "Cannot use superglobal variable $" + name + " as lexical variable."
}
func closureCaptureDuplicate(name string) string {
	return "Cannot use lexical variable $" + name + " since a parameter with the same name already exists."
}

// No lexical use clause means no parameter-name extraction or allocation.
// Ordinary signatures keep names in the shared small stack set.
func appendInvalidClosureCaptures(filename string, decl *syntax.RedNode, issues *[]AnalysisIssue) {
	var params, captures syntaxChildRef
	offset := decl.Offset
	for _, child := range decl.Green.Children() {
		if child == nil {
			continue
		}
		switch child.Kind() {
		case syntax.KindParamList:
			params = syntaxChildRef{green: child, offset: offset}
		case syntax.KindClosureUseClause:
			captures = syntaxChildRef{green: child, offset: offset}
		}
		if captures.green != nil {
			break
		}
		offset += child.Width()
	}
	if captures.green == nil {
		return
	}
	names := closureParameterNames(params.green)
	appendClosureCaptureItems(filename, decl.File, captures, &names, issues)
}

func closureParameterNames(params *syntax.GreenNode) parameterNameSet {
	var names parameterNameSet
	if params == nil {
		return names
	}
	for _, p := range params.Children() {
		if p != nil && p.Kind() == syntax.KindParam {
			if name := parameterDeclarationName(p); name != "" {
				names.repeated(name)
			}
		}
	}
	return names
}
func (s *parameterNameSet) contains(name string) bool {
	if s.wide != nil {
		_, ok := s.wide[name]
		return ok
	}
	for i := 0; i < s.used; i++ {
		if s.small[i] == name {
			return true
		}
	}
	return false
}

func invalidClosureCaptureMessage(name string, params *parameterNameSet) string {
	switch name {
	case "this":
		return closureCaptureThis
	case "GLOBALS", "_SERVER", "_GET", "_POST", "_FILES", "_COOKIE", "_SESSION", "_REQUEST", "_ENV":
		return closureCaptureGlobal(name)
	}
	if params.contains(name) {
		return closureCaptureDuplicate(name)
	}
	return ""
}

// Each occurrence is checked independently. A by-reference capture starts at
// its ampersand, even when the variable is written on the following line.
func appendClosureCaptureItems(filename string, file *syntax.File, captures syntaxChildRef, params *parameterNameSet, issues *[]AnalysisIssue) {
	var amp syntaxChildRef
	offset := captures.offset
	for _, child := range captures.green.Children() {
		if child == nil {
			continue
		}
		switch child.TokenType() {
		case token.T_AMPERSAND:
			amp = syntaxChildRef{green: child, offset: offset}
		case token.T_VARIABLE:
			name := syntax.VariableName(&syntax.RedNode{Green: child})
			if message := invalidClosureCaptureMessage(name, params); message != "" {
				appendClosureCaptureIssue(filename, file, syntaxChildRef{green: child, offset: offset}, amp, message, issues)
			}
			amp = syntaxChildRef{}
		case token.T_COMMA:
			amp = syntaxChildRef{}
		}
		offset += child.Width()
	}
}
func appendClosureCaptureIssue(filename string, file *syntax.File, capture, amp syntaxChildRef, message string, issues *[]AnalysisIssue) {
	n := syntax.RedNode{File: file, Green: capture.green, Offset: capture.offset}
	finding := issueSpanRed(filename, &n, level0LanguageCode, message)
	if amp.green != nil {
		start := syntax.RedNode{File: file, Green: amp.green, Offset: amp.offset}
		p := start.Pos()
		finding.Line, finding.Column = p.Line, p.Column
	}
	*issues = append(*issues, finding)
}
