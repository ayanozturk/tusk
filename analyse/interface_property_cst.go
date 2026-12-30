package analyse

import (
	"bytes"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const (
	interfaceNonHookedProperty = "Interfaces can only include hooked properties."
	interfaceNonPublicProperty = "Interfaces cannot include non-public properties."
	interfaceReadonlyProperty  = "Interfaces cannot include readonly hooked properties."
	interfaceStaticProperty    = "Hooked properties cannot be static."
	interfaceAbstractProperty  = "Property in interface cannot be explicitly abstract."
	interfaceFinalProperty     = "Interfaces cannot include final properties."
	interfaceFinalHook         = "Property hook cannot be both abstract and final."
	interfaceHookBody          = "Interfaces cannot include property hooks with bodies."
)

type declarationModifierFlags uint8

const (
	declFlagNonPublic declarationModifierFlags = 1 << iota
	declFlagReadonly
	declFlagStatic
	declFlagAbstract
	declFlagFinal
	declFlagPublic
)

func declarationFlags(g *syntax.GreenNode) declarationModifierFlags {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindModifierList {
			return declarationModifierFlagsFromList(child.Children())
		}
		if child.Kind() != syntax.KindAttributeList {
			break
		}
	}
	return 0
}

func declarationModifierFlagsFromList(parts []*syntax.GreenNode) declarationModifierFlags {
	var flags declarationModifierFlags
	for i := 0; i < len(parts); i++ {
		if parts[i] == nil {
			continue
		}
		kind := parts[i].TokenType()
		if isVisibilityModifier(kind) && isSetterVisibility(parts, i) {
			i += 3
			continue
		}
		switch kind {
		case token.T_PRIVATE, token.T_PROTECTED:
			flags |= declFlagNonPublic
		case token.T_PUBLIC:
			flags |= declFlagPublic
		case token.T_READONLY:
			flags |= declFlagReadonly
		case token.T_STATIC:
			flags |= declFlagStatic
		case token.T_ABSTRACT:
			flags |= declFlagAbstract
		case token.T_FINAL:
			flags |= declFlagFinal
		}
	}
	return flags
}

func interfacePropertyViolation(g *syntax.GreenNode) string {
	var hooks *syntax.GreenNode
	for _, child := range g.Children() {
		if child != nil && child.Kind() == syntax.KindPropertyHookList {
			hooks = child
			break
		}
	}
	if hooks == nil || !hasPropertyHook(hooks) {
		return interfaceNonHookedProperty
	}
	flags := declarationFlags(g)
	switch {
	case flags&declFlagNonPublic != 0 && flags&declFlagPublic == 0:
		return interfaceNonPublicProperty
	case flags&declFlagReadonly != 0:
		return interfaceReadonlyProperty
	case flags&declFlagStatic != 0:
		return interfaceStaticProperty
	case flags&declFlagAbstract != 0:
		return interfaceAbstractProperty
	case flags&declFlagFinal != 0:
		return interfaceFinalProperty
	}
	return interfaceHookViolation(hooks)
}

func hasPropertyHook(hooks *syntax.GreenNode) bool {
	for _, child := range hooks.Children() {
		if child != nil && child.Kind() == syntax.KindPropertyHook {
			return true
		}
	}
	return false
}

func interfaceHookViolation(hooks *syntax.GreenNode) string {
	var body bool
	for _, hook := range hooks.Children() {
		if hook == nil || hook.Kind() != syntax.KindPropertyHook {
			continue
		}
		if declarationFlags(hook)&declFlagFinal != 0 {
			return interfaceFinalHook
		}
		body = body || propertyHookHasBody(hook)
	}
	if body {
		return interfaceHookBody
	}
	return ""
}

func propertyHookHasBody(hook *syntax.GreenNode) bool {
	for _, child := range hook.Children() {
		if child != nil && (child.Kind() == syntax.KindStatementList || child.TokenType() == token.T_DOUBLE_ARROW) {
			return true
		}
	}
	return false
}

// Property diagnostics use each physical variable item, not the statement's
// attributes or first modifier. Multi-property declarations keep multiplicity.
func appendInterfacePropertyIssues(filename string, owner *syntax.RedNode, issues *[]AnalysisIssue) {
	_, members := classLikeNameAndMembers(owner)
	if members.green == nil {
		return
	}
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if member.Kind() == syntax.KindPropertyDecl {
			if message := interfacePropertyViolation(member); message != "" {
				appendInterfacePropertyItems(filename, owner.File, member, offset, message, issues)
			}
		}
		offset += member.Width()
	}
}

func appendInterfacePropertyItems(filename string, file *syntax.File, g *syntax.GreenNode, offset int, message string, issues *[]AnalysisIssue) {
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if child.TokenType() == token.T_VARIABLE {
			n := syntax.RedNode{File: file, Green: child, Offset: offset}
			*issues = append(*issues, issueSpanRed(filename, &n, level0ClassModelCode, message))
		}
		offset += child.Width()
	}
}

func appendInterfacePropertyScopeIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Green == nil || len(res.Diagnostics) != 0 || !projectionHasSpelling(res.File.Source, "interface") || bytes.IndexByte(res.File.Source, '$') < 0 {
		return
	}
	appendScopedDeclarationChecks(filename, res, declarationChecks{properties: true}, issues)
}
