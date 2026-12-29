package analyse

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const strictTypesNotFirst = "Declare strict_types must be the very first statement."

// appendDeclareStrictTypesIssues implements the directly reachable file,
// namespace and named function/method subset of PHPStan's DeclareStrictTypesRule.
// Unproven control-flow and trait expansion are deliberately not diagnosed.
func appendDeclareStrictTypesIssues(filename string, res *syntax.ParseResult, issues *[]AnalysisIssue) {
	if res == nil || res.File == nil || res.File.Root == nil || len(res.Diagnostics) > 0 {
		return
	}
	last := bytes.LastIndex(res.File.Source, []byte("strict_types"))
	if last < 0 {
		return
	}
	// Most files contain precisely one valid opening declaration. Do not
	// walk later statements or function bodies once the final candidate
	// spelling is behind us.
	check := strictTypesCheck{filename: filename, file: res.File, issues: issues, first: true, last: last}
	check.list(res.File.Green, 0)
}

type strictTypesCheck struct {
	filename string
	file     *syntax.File
	issues   *[]AnalysisIssue
	first    bool
	last     int
}

func (c *strictTypesCheck) list(g *syntax.GreenNode, offset int) bool {
	for _, n := range g.Children() {
		if offset > c.last {
			return true
		}
		if n == nil {
			continue
		}
		start := offset
		offset += n.Width()
		switch n.Kind() {
		case syntax.KindToken:
			if n.TokenType() == token.T_INLINE_HTML && !bytes.HasPrefix(c.file.Source[start:offset], []byte("#!")) {
				c.first = false
			}
		case syntax.KindEmptyStmt:
			if emptyStatementHasComment(n) {
				c.first = false
			}
		case syntax.KindDeclareStmt:
			c.directive(n, start)
			c.first = false
			// A declaration body may terminate. Do not infer continuation.
			for _, child := range n.Children() {
				if child.Kind() == syntax.KindStatementList {
					return false
				}
			}
		case syntax.KindNamespaceDecl:
			c.first = false
			childOffset := start
			for _, child := range n.Children() {
				if child.Kind() == syntax.KindStatementList {
					if !c.list(child, childOffset) {
						return false
					}
				}
				childOffset += child.Width()
			}
		case syntax.KindFunctionDecl:
			c.first = false
			c.functionBody(n, start)
		case syntax.KindClassDecl, syntax.KindEnumDecl:
			c.first = false
			c.classMethods(n, start)
		case syntax.KindInterfaceDecl, syntax.KindTraitDecl, syntax.KindUseDecl, syntax.KindConstDecl:
			c.first = false
		case syntax.KindEchoStmt:
			// Only a literal echo is a proven simple continuation.
			for _, child := range n.Children() {
				if !child.IsToken() && child.Kind() != syntax.KindLiteralExpr && child.Kind() != syntax.KindStringLiteral {
					return false
				}
				if child.Kind() == syntax.KindStringLiteral {
					return false // interpolated expressions are not a guaranteed continuation
				}
			}
			c.first = false
		default:
			// A goto, return, throw, never call, or conditional may make
			// subsequent declarations unreachable in the reference analyser.
			return false
		}
	}
	return true
}

// Named functions and concrete class/enum methods are analysed by the
// reference even when not called. A return terminates only the nested scope;
// it cannot stop the enclosing file or next method from being analysed.
func (c *strictTypesCheck) functionBody(g *syntax.GreenNode, offset int) {
	for _, child := range g.Children() {
		if offset > c.last {
			return
		}
		if child.Kind() == syntax.KindStatementList {
			c.list(child, offset)
			return
		}
		offset += child.Width()
	}
}

func (c *strictTypesCheck) classMethods(g *syntax.GreenNode, offset int) {
	for _, child := range g.Children() {
		if offset > c.last {
			return
		}
		if child.Kind() == syntax.KindMemberList {
			memberOffset := offset
			for _, member := range child.Children() {
				if memberOffset > c.last {
					return
				}
				// The CST uses FunctionDecl for concrete methods and MethodDecl for abstract ones.
				if member.Kind() == syntax.KindFunctionDecl || member.Kind() == syntax.KindMethodDecl {
					c.functionBody(member, memberOffset)
				}
				memberOffset += member.Width()
			}
			return
		}
		offset += child.Width()
	}
}

func (c *strictTypesCheck) directive(n *syntax.GreenNode, offset int) {
	for _, child := range n.Children() {
		if child.Kind() != syntax.KindTokenList {
			continue
		}
		parts := child.Children()
		for i := 0; i+2 < len(parts); i++ {
			if i != 0 && parts[i-1].TokenType() != token.T_COMMA {
				continue
			}
			if parts[i].TokenType() != token.T_STRING || parts[i+1].TokenType() != token.T_ASSIGN {
				continue
			}
			key, ok := parts[i].Token()
			if !ok || key.Literal != "strict_types" {
				continue
			}
			j := i + 2
			for j < len(parts) && parts[j].TokenType() != token.T_COMMA {
				j++
			}
			valid, shown, supported := strictTypesLiteral(parts[i+2 : j])
			if !supported {
				return
			}
			node := syntax.RedNode{File: c.file, Green: n, Offset: offset}
			if !valid {
				*c.issues = append(*c.issues, issueSpanRed(c.filename, &node, level0LanguageCode,
					fmt.Sprintf("Declare strict_types must have 0 or 1 as its value, %s given.", shown)))
			} else if !c.first {
				*c.issues = append(*c.issues, issueSpanRed(c.filename, &node, level0LanguageCode, strictTypesNotFirst))
			}
			return // the reference considers only the first strict_types directive
		}
	}
}

// strictTypesLiteral recognises integer and other simple scalar forms and integer addition
// verified against the stock PHPStan parser. Unsupported expressions remain
// outside the proven subset, rather than inventing parse-error findings.
func strictTypesLiteral(parts []*syntax.GreenNode) (valid bool, shown string, supported bool) {
	if len(parts) == 2 && (parts[0].TokenType() == token.T_PLUS || parts[0].TokenType() == token.T_MINUS) {
		op, ok := parts[0].Token()
		value, ok2 := parts[1].Token()
		if ok && ok2 && (value.Type == token.T_LNUMBER || value.Type == token.T_DNUMBER) {
			return false, op.Literal + value.Literal, true
		}
		return false, "", false
	}
	if len(parts) == 3 && parts[1].TokenType() == token.T_PLUS &&
		parts[0].TokenType() == token.T_LNUMBER && parts[2].TokenType() == token.T_LNUMBER {
		a, _ := parts[0].Token()
		b, _ := parts[2].Token()
		left, leftErr := strconv.ParseInt(strings.ReplaceAll(a.Literal, "_", ""), 0, 64)
		right, rightErr := strconv.ParseInt(strings.ReplaceAll(b.Literal, "_", ""), 0, 64)
		if leftErr == nil && rightErr == nil {
			return false, strconv.FormatInt(left, 10) + " + " + strconv.FormatInt(right, 10), true
		}
	}
	if len(parts) != 1 {
		return false, "", false
	}
	v, ok := parts[0].Token()
	if !ok {
		return false, "", false
	}
	switch v.Type {
	case token.T_LNUMBER:
		i, err := strconv.ParseInt(strings.ReplaceAll(v.Literal, "_", ""), 0, 64)
		if err != nil {
			return false, "", false
		}
		return i == 0 || i == 1, strconv.FormatInt(i, 10), true
	case token.T_DNUMBER, token.T_CONSTANT_ENCAPSED_STRING:
		return false, v.Literal, true
	default:
		switch strings.ToLower(v.Literal) {
		case "true", "false", "null":
			return false, "\\" + strings.ToLower(v.Literal), true
		}
		return false, "", false
	}
}
