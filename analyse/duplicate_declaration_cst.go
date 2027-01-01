package analyse

import (
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

// Direct named class-like declarations share three separate symbol spaces.
// Constants and enum cases collide; properties are case-sensitive and method
// names use PHP's ASCII case folding. Promoted properties are checked after
// all explicit properties, regardless of source order. The same method pass
// checks interface visibility, avoiding a separate signature scan.
type duplicateMemberCheck struct {
	filename                       string
	owner                          *syntax.RedNode
	name                           syntaxChildRef
	namespace                      string
	display                        string
	interfaceVisibility            bool
	constants, properties, methods parameterNameSet
	issues                         *[]AnalysisIssue
}

func appendDuplicateNamedMembers(filename string, owner *syntax.RedNode, namespace string, issues *[]AnalysisIssue) {
	name, members := classLikeNameAndMembers(owner)
	if name.green == nil || members.green == nil {
		return
	}
	c := duplicateMemberCheck{filename: filename, owner: owner, name: name, namespace: namespace, issues: issues, interfaceVisibility: owner.Kind() == syntax.KindInterfaceDecl}
	c.checkPropertiesAndConstants(members)
	c.checkMethods(members)
}

func (c *duplicateMemberCheck) checkPropertiesAndConstants(members syntaxChildRef) {
	var attribute syntaxChildRef
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		decl := syntax.RedNode{File: c.owner.File, Green: member, Offset: offset}
		switch member.Kind() {
		case syntax.KindClassConstDecl:
			c.checkConstants(&decl)
		case syntax.KindEnumCase:
			c.checkEnumCase(&decl, attribute)
		case syntax.KindPropertyDecl:
			c.checkProperties(&decl)
		}
		attribute = nextDeclarationAttribute(attribute, member, offset)
		offset += member.Width()
	}
}

func (c *duplicateMemberCheck) checkConstants(decl *syntax.RedNode) {
	offset := decl.Offset
	children := decl.Green.Children()
	for i, child := range children {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindUnqualifiedName && i+1 < len(children) && children[i+1].TokenType() == token.T_ASSIGN {
			n := syntax.RedNode{File: decl.File, Green: child, Offset: offset}
			name := syntax.NameText(&n)
			if name != "" && c.constants.repeated(name) {
				c.report(&n, syntaxChildRef{}, "constant", name)
			}
		}
		offset += child.Width()
	}
}

func (c *duplicateMemberCheck) checkEnumCase(decl *syntax.RedNode, attribute syntaxChildRef) {
	name := interfaceMethodName(decl)
	if name != "" && c.constants.repeated(name) {
		c.report(decl, attribute, "enum case", name)
	}
}

func (c *duplicateMemberCheck) checkProperties(decl *syntax.RedNode) {
	offset := decl.Offset
	for _, child := range decl.Green.Children() {
		if child == nil {
			continue
		}
		if child.TokenType() == token.T_VARIABLE {
			name := syntax.VariableName(&syntax.RedNode{Green: child})
			if name != "" && c.properties.repeated(name) {
				n := syntax.RedNode{File: decl.File, Green: child, Offset: offset}
				c.report(&n, syntaxChildRef{}, "property", "$"+name)
			}
		}
		offset += child.Width()
	}
}

func (c *duplicateMemberCheck) checkMethods(members syntaxChildRef) {
	var attribute syntaxChildRef
	offset := members.offset
	for _, member := range members.green.Children() {
		if member == nil {
			continue
		}
		if member.Kind() == syntax.KindFunctionDecl || member.Kind() == syntax.KindMethodDecl {
			decl := syntax.RedNode{File: c.owner.File, Green: member, Offset: offset}
			c.checkMethod(&decl, attribute)
		}
		attribute = nextDeclarationAttribute(attribute, member, offset)
		offset += member.Width()
	}
}

func (c *duplicateMemberCheck) checkMethod(decl *syntax.RedNode, attribute syntaxChildRef) {
	name := interfaceMethodName(decl)
	if name == "" {
		return
	}
	if c.interfaceVisibility && hasNonPublicDeclarationVisibility(decl.Green) {
		*c.issues = append(*c.issues, declarationIssueSpan(c.filename, decl, attribute, interfaceMethodVisibilityMessage(c.displayName(), name)))
	}
	key := asciiFoldMethodName(name)
	if key == "__construct" {
		c.checkPromotedProperties(decl)
	}
	if c.methods.repeated(key) {
		c.report(decl, attribute, "method", name+"()")
	}
}

func asciiFoldMethodName(name string) string {
	for i := 0; i < len(name); i++ {
		if name[i] < 'A' || name[i] > 'Z' {
			continue
		}
		folded := []byte(name)
		for j := i; j < len(folded); j++ {
			if folded[j] >= 'A' && folded[j] <= 'Z' {
				folded[j] += 'a' - 'A'
			}
		}
		return string(folded)
	}
	return name
}

func (c *duplicateMemberCheck) checkPromotedProperties(decl *syntax.RedNode) {
	offset := decl.Offset
	for _, child := range decl.Green.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindParamList {
			c.checkPromotedList(decl.File, child, offset)
			return
		}
		offset += child.Width()
	}
}

func (c *duplicateMemberCheck) checkPromotedList(file *syntax.File, list *syntax.GreenNode, offset int) {
	for _, param := range list.Children() {
		if param == nil {
			continue
		}
		if param.Kind() == syntax.KindParam && hasPromotionModifier(param) {
			name := parameterDeclarationName(param)
			if name != "" && c.properties.repeated(name) {
				n := syntax.RedNode{File: file, Green: param, Offset: offset}
				c.report(&n, syntaxChildRef{}, "property", "$"+name)
			}
		}
		offset += param.Width()
	}
}

func hasPromotionModifier(param *syntax.GreenNode) bool {
	for _, child := range param.Children() {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindModifierList {
			return true
		}
		if child.Kind() != syntax.KindAttributeList {
			return false
		}
	}
	return false
}

func (c *duplicateMemberCheck) displayName() string {
	if c.display == "" {
		c.display = constantOwnerDisplayName(c.owner, c.name, FileTypeContext{Namespace: c.namespace})
	}
	return c.display
}

func (c *duplicateMemberCheck) report(n *syntax.RedNode, attribute syntaxChildRef, kind, name string) {
	message := "Cannot redeclare " + kind + " " + c.displayName() + "::" + name + "."
	*c.issues = append(*c.issues, declarationIssueSpan(c.filename, n, attribute, message))
}
