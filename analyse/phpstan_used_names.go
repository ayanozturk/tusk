package analyse

import (
	"strings"

	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

type usedNameDeclaration struct {
	namespace string
	name      string
}

type usedNameScope struct {
	namespace    string
	namespaceKey string
	occupied     map[string]struct{}
}

type usedNamesCheck struct {
	filename string
	file     *syntax.File
	issues   *[]AnalysisIssue
	declared map[usedNameDeclaration]struct{}
}

// The reference reads only the file's immediate statements and immediate
// namespace members. Imports reset with each namespace block, while successful
// class-like declarations persist for later declarations in that namespace.
func appendUsedNameIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Root == nil || len(res.Diagnostics) != 0 {
		return
	}
	check := usedNamesCheck{
		filename: filename,
		file:     res.File,
		issues:   issues,
		declared: make(map[usedNameDeclaration]struct{}),
	}
	check.statements(res.File.Root, usedNameScope{occupied: make(map[string]struct{})})
}

func (c *usedNamesCheck) statements(list *syntax.RedNode, scope usedNameScope) {
	var attribute syntaxChildRef
	offset := list.Offset
	for _, green := range list.Green.Children() {
		if green == nil {
			continue
		}
		switch green.Kind() {
		case syntax.KindNamespaceDecl:
			namespace := syntax.RedNode{File: c.file, Green: green, Offset: offset}
			name := syntaxNamespaceDeclName(&namespace)
			inner := usedNameScope{name, foldUsedName(name), make(map[string]struct{})}
			if body := namespace.FirstChildOfKind(syntax.KindStatementList); body != nil {
				c.statements(body, inner)
			} else {
				scope = inner
			}
		case syntax.KindUseDecl:
			c.imports(green, offset, scope.occupied)
		case syntax.KindClassDecl, syntax.KindInterfaceDecl, syntax.KindTraitDecl, syntax.KindEnumDecl:
			decl := syntax.RedNode{File: c.file, Green: green, Offset: offset}
			c.declaration(&decl, attribute, scope)
		}
		attribute = nextDeclarationAttribute(attribute, green, offset)
		offset += green.Width()
	}
}

func (c *usedNamesCheck) declaration(decl *syntax.RedNode, attribute syntaxChildRef, scope usedNameScope) {
	name, _ := classLikeNameAndMembers(decl)
	spelling := c.nameText(name)
	if spelling == "" {
		return
	}
	key := foldUsedName(spelling)
	declarationKey := usedNameDeclaration{scope.namespaceKey, key}
	_, occupied := scope.occupied[key]
	_, declared := c.declared[declarationKey]
	if occupied || declared {
		kind := "class"
		switch decl.Kind() {
		case syntax.KindInterfaceDecl:
			kind = "interface"
		case syntax.KindTraitDecl:
			kind = "trait"
		case syntax.KindEnumDecl:
			kind = "enum"
		}
		if scope.namespace != "" {
			spelling = scope.namespace + `\` + spelling
		}
		finding := declarationIssueSpan(c.filename, decl, attribute, "Cannot declare "+kind+" "+spelling+" because the name is already in use.")
		finding.Code = level0SymbolsCode
		*c.issues = append(*c.issues, finding)
		return
	}
	scope.occupied[key] = struct{}{}
	c.declared[declarationKey] = struct{}{}
}

func (c *usedNamesCheck) imports(list *syntax.GreenNode, offset int, occupied map[string]struct{}) {
	for _, child := range list.Children() {
		if child == nil {
			continue
		}
		if isNonClassImport(child) {
			return
		}
		if child.Kind() == syntax.KindUseClause {
			c.importClause(child, offset, "", occupied)
		}
		offset += child.Width()
	}
}

func (c *usedNamesCheck) importClause(clause *syntax.GreenNode, offset int, prefix string, occupied map[string]struct{}) {
	var name, alias syntaxChildRef
	childOffset := offset
	for _, child := range clause.Children() {
		if child == nil {
			continue
		}
		if isNonClassImport(child) {
			return
		}
		if syntax.IsNameKind(child.Kind()) {
			if name.green == nil {
				name = syntaxChildRef{green: child, offset: childOffset}
			} else {
				alias = syntaxChildRef{green: child, offset: childOffset}
			}
		}
		if child.Kind() == syntax.KindUseGroup {
			groupPrefix := strings.Trim(c.nameText(name), `\`)
			c.importGroup(child, childOffset, groupPrefix, occupied)
			return
		}
		childOffset += child.Width()
	}
	c.recordImport(clause, offset, name, alias, prefix, occupied)
}

func (c *usedNamesCheck) importGroup(group *syntax.GreenNode, offset int, prefix string, occupied map[string]struct{}) {
	for _, item := range group.Children() {
		if item == nil {
			continue
		}
		if item.Kind() == syntax.KindUseClause {
			c.importClause(item, offset, prefix, occupied)
		}
		offset += item.Width()
	}
}

func (c *usedNamesCheck) recordImport(clause *syntax.GreenNode, offset int, name, alias syntaxChildRef, prefix string, occupied map[string]struct{}) {
	spelling := strings.TrimPrefix(c.nameText(name), `\`)
	if spelling == "" {
		return
	}
	local := c.nameText(alias)
	if local == "" {
		local = syntax.UnqualifiedTail(spelling)
	}
	key := foldUsedName(local)
	if _, exists := occupied[key]; exists {
		if prefix != "" {
			spelling = prefix + `\` + spelling
		}
		item := syntax.RedNode{File: c.file, Green: clause, Offset: offset}
		message := "Cannot use " + spelling + " as " + local + " because the name is already in use."
		*c.issues = append(*c.issues, issueSpanRed(c.filename, &item, level0SymbolsCode, message))
		return
	}
	occupied[key] = struct{}{}
}

func (c *usedNamesCheck) nameText(ref syntaxChildRef) string {
	return syntax.NameText(&syntax.RedNode{File: c.file, Green: ref.green, Offset: ref.offset})
}

func isNonClassImport(g *syntax.GreenNode) bool {
	return g.IsToken() && (g.TokenType() == token.T_FUNCTION || g.TokenType() == token.T_CONST)
}

// PHP's strtolower folds ASCII bytes even in names containing non-ASCII
// bytes. Unicode casing would make distinct PHP aliases collide.
func foldUsedName(name string) string {
	for i := range len(name) {
		if name[i] >= 'A' && name[i] <= 'Z' {
			folded := []byte(name)
			for j := i; j < len(folded); j++ {
				if folded[j] >= 'A' && folded[j] <= 'Z' {
					folded[j] += 'a' - 'A'
				}
			}
			return string(folded)
		}
	}
	return name
}
