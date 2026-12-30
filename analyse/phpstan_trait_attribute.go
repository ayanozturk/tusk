package analyse

import (
	"bytes"
	"strings"

	"github.com/ayanozturk/tusk/syntax"
)

const traitAttributeMessage = "Trait cannot be an Attribute class."

// The reference checks the trait declaration itself, not each consuming
// class. In particular, a trait declared after return or in a statically
// false branch is still visited. The CST traversal intentionally does not use
// executable-statement reachability or the ordinary declaration lowering path.
func appendTraitAttributeIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Root == nil || len(res.Diagnostics) > 0 {
		return
	}
	last := bytes.LastIndex(res.File.Source, []byte("#["))
	if last < 0 || !containsTraitSpelling(res.File.Source) {
		return
	}
	check := traitAttributeCheck{filename: filename, file: res.File, issues: issues, lastAttribute: last}
	check.walk(res.File.Green, 0, "", nil)
}

// A cheap non-allocating prefilter for the case-insensitive PHP keyword.
// Substrings in comments or strings may enter the CST walk, but cannot emit
// a finding. Files without attributes or a trait spelling never recurse.
func containsTraitSpelling(source []byte) bool {
	for i := 0; i+5 <= len(source); i++ {
		if (source[i] == 't' || source[i] == 'T') && bytes.EqualFold(source[i:i+5], []byte("trait")) {
			return true
		}
	}
	return false
}

type traitAttributeCheck struct {
	filename      string
	file          *syntax.File
	issues        *[]AnalysisIssue
	lastAttribute int
}

func (c *traitAttributeCheck) walk(g *syntax.GreenNode, offset int, namespace string, aliases map[string]string) {
	var attributes syntaxChildRef
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		if offset > c.lastAttribute && attributes.green == nil {
			return
		}
		start := offset
		offset += child.Width()
		// Keep the common recursive walk allocation-free. Bind a red view only
		// for node kinds that actually need names or diagnostic positions.
		switch child.Kind() {
		case syntax.KindAttributeList:
			attributes = syntaxChildRef{green: child, offset: start}
			continue
		case syntax.KindNamespaceDecl:
			node := syntax.RedNode{File: c.file, Green: child, Offset: start}
			name := syntaxNamespaceDeclName(&node)
			bodyOffset := start
			bracketed := false
			for _, part := range child.Children() {
				if part.Kind() == syntax.KindStatementList {
					c.walk(part, bodyOffset, name, nil)
					bracketed = true
					break
				}
				bodyOffset += part.Width()
			}
			if !bracketed {
				namespace, aliases = name, nil
			}
		case syntax.KindUseDecl:
			node := syntax.RedNode{File: c.file, Green: child, Offset: start}
			if aliases == nil {
				aliases = make(map[string]string)
			}
			syntax.AppendTypedUseAliases(&node, aliases, nil, nil)
		case syntax.KindTraitDecl:
			if attributes.green != nil && c.isAttributeClass(attributes, namespace, aliases) {
				node := syntax.RedNode{File: c.file, Green: child, Offset: start}
				issue := issueSpanRed(c.filename, &node, level0LanguageCode, traitAttributeMessage)
				attrNode := syntax.RedNode{File: c.file, Green: attributes.green, Offset: attributes.offset}
				startPos := attrNode.Pos()
				issue.Line, issue.Column = startPos.Line, startPos.Column
				*c.issues = append(*c.issues, issue)
			}
			// The reference analyses declarations nested in a trait method
			// in its consuming class contexts. Do not report unsupported
			// nested declarations without those contexts.
		default:
			if !child.IsToken() {
				c.walk(child, start, namespace, aliases)
			}
		}
		attributes = syntaxChildRef{}
	}
}

func (c *traitAttributeCheck) isAttributeClass(attributes syntaxChildRef, namespace string, aliases map[string]string) bool {
	root := syntax.RedNode{File: c.file, Green: attributes.green, Offset: attributes.offset}
	found := false
	root.ForEachChildDesc(func(group *syntax.GreenNode, groupOffset int) bool {
		if group.Kind() != syntax.KindAttributeGroup {
			return true
		}
		groupNode := syntax.RedNode{File: c.file, Green: group, Offset: groupOffset}
		groupNode.ForEachChildDesc(func(attribute *syntax.GreenNode, attributeOffset int) bool {
			if attribute.Kind() != syntax.KindAttribute {
				return true
			}
			attrNode := syntax.RedNode{File: c.file, Green: attribute, Offset: attributeOffset}
			attrNode.ForEachChildDesc(func(name *syntax.GreenNode, nameOffset int) bool {
				if !syntax.IsNameKind(name.Kind()) {
					return true
				}
				nameNode := syntax.RedNode{File: c.file, Green: name, Offset: nameOffset}
				found = strings.EqualFold(resolveClassLikeInContext(namespace, aliases, syntax.NameText(&nameNode)), "Attribute")
				return false
			})
			return !found
		})
		return !found
	})
	return found
}
