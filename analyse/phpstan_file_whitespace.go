package analyse

import (
	"bytes"
	"sort"
	"unicode/utf8"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
	"github.com/ayanozturk/tusk/token"
)

const (
	level0FileWhitespaceCode = "Level0.FileWhitespace"
	fileWhitespaceBOM        = "\xef\xbb\xbf"
	fileWhitespaceBOMMessage = "File begins with a UTF-8 BOM. Remove it to avoid sending bytes before headers."
	fileWhitespaceEndMessage = "Trailing whitespace after PHP output. Remove the closing PHP tag or the whitespace."
)

func init() {
	RegisterAnalysisRuleWithLevel(level0FileWhitespaceCode, 0, "level0", checkFileWhitespace)
}

func checkFileWhitespace(filename string, _ []ast.Node, ctx *AnalysisContext) []AnalysisIssue {
	if ctx == nil {
		return nil
	}
	source := ctx.Content
	if len(source) == 0 && ctx.Parsed != nil && ctx.Parsed.File != nil {
		source = ctx.Parsed.File.Source
	}
	// Most analyzed PHP files have neither a BOM nor a close tag. A file
	// containing only inline whitespace can also be flagged without a tag.
	if !possiblyHasFileWhitespace(source) {
		return nil
	}
	res := sharedParseResult(ctx, source)
	if res == nil || res.File == nil || res.File.Root == nil || len(res.Diagnostics) > 0 {
		return nil
	}

	check := fileWhitespaceCheck{filename: filename, file: res.File}
	if first := res.File.Root.Child(0); first != nil && first.Green.TokenType() == token.T_INLINE_HTML &&
		first.Span().Len() == len(fileWhitespaceBOM) && bytes.HasPrefix(source, []byte(fileWhitespaceBOM)) {
		check.issues = append(check.issues, issueSpanRed(filename, first, level0FileWhitespaceCode, fileWhitespaceBOMMessage))
	}
	check.checkList(res.File.Green, 0, false, false)
	return check.issues
}

func possiblyHasFileWhitespace(src []byte) bool {
	return len(src) != 0 && (bytes.HasPrefix(src, []byte(fileWhitespaceBOM)) || bytes.Contains(src, []byte("?>")) ||
		(isFileWhitespace(src[0]) && isOnlyFileWhitespace(src)))
}

func isFileWhitespace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	}
	return false
}

func isOnlyFileWhitespace(src []byte) bool {
	for _, c := range src {
		if !isFileWhitespace(c) {
			return false
		}
	}
	return true
}

type fileWhitespaceCheck struct {
	filename string
	file     *syntax.File
	issues   []AnalysisIssue
	lines    token.LineTable
}

func (c *fileWhitespaceCheck) checkList(g *syntax.GreenNode, offset int, enclosed, terminalComment bool) {
	last := syntax.Span{}
	unbracedNamespace := false
	for _, child := range g.Children() {
		if child == nil {
			continue
		}
		start := offset
		offset += child.Width()
		switch child.Kind() {
		case syntax.KindNamespaceDecl:
			// Unbraced namespaces own their following file siblings. Each
			// namespace contributes its own last statement, not the file's.
			if unbracedNamespace {
				c.appendTrailing(last)
			}
			last = syntax.Span{}
			unbracedNamespace = !c.checkBody(child, start)
		case syntax.KindDeclareStmt:
			last = syntax.Span{}
			c.checkBody(child, start)
		case syntax.KindEmptyStmt:
			// The reference drops a bare semicolon, but may retain a
			// comment associated with it as a no-op statement.
			if emptyStatementHasComment(child) {
				last = syntax.Span{}
			}
		case syntax.KindToken:
			last = c.nextWhitespace(child, syntax.Span{Start: start, End: offset}, last, enclosed)
		default:
			last = syntax.Span{}
		}
	}
	if !terminalComment {
		c.appendTrailing(last)
	}
}

func emptyStatementHasComment(g *syntax.GreenNode) bool {
	for _, child := range g.Children() {
		if child.HasCommentTrivia() {
			return true
		}
	}
	return false
}

func (c *fileWhitespaceCheck) nextWhitespace(g *syntax.GreenNode, span, prior syntax.Span, enclosed bool) syntax.Span {
	switch g.TokenType() {
	case token.T_INLINE_HTML:
		// PHP consumes a lone CR immediately after a close tag as well
		// as LF/CRLF. Tusk retains this rare CR in its HTML token.
		start := span.Start
		if start >= 2 && start < span.End && c.file.Source[start] == '\r' &&
			c.file.Source[start-2] == '?' && c.file.Source[start-1] == '>' {
			span.Start++
		}
		if span.Start < span.End {
			return span
		}
		return prior
	case token.T_OPEN_TAG:
		return prior
	case token.T_CLOSE_TAG, token.T_EOF:
		if !g.HasCommentTrivia() {
			return prior
		}
	case token.T_LBRACE, token.T_RBRACE:
		if enclosed && !g.HasCommentTrivia() {
			return prior
		}
	}
	return syntax.Span{}
}

func (c *fileWhitespaceCheck) checkBody(g *syntax.GreenNode, offset int) bool {
	children := g.Children()
	for i, child := range children {
		if child == nil {
			continue
		}
		if child.Kind() == syntax.KindStatementList {
			// In alternate declare syntax, the terminator is outside
			// the statement list. An attached comment is a final no-op.
			terminalComment := i+1 < len(children) && children[i+1].TokenType() == token.T_ENDDECLARE &&
				children[i+1].HasCommentTrivia()
			c.checkList(child, offset, true, terminalComment)
			return true
		}
		offset += child.Width()
	}
	return false
}

func (c *fileWhitespaceCheck) appendTrailing(span syntax.Span) {
	if span.Start >= span.End || !isOnlyFileWhitespace(c.file.Source[span.Start:span.End]) {
		return
	}
	line, column := c.position(span.Start)
	endLine, endColumn := c.position(span.End)
	c.issues = append(c.issues, AnalysisIssue{
		Filename: c.filename, Line: line, Column: column, EndLine: endLine, EndColumn: endColumn,
		Code: level0FileWhitespaceCode, Message: fileWhitespaceEndMessage,
	})
}

func (c *fileWhitespaceCheck) position(offset int) (line, column int) {
	if c.lines == nil {
		c.lines = c.file.Lines
		source := c.file.Source
		for i, b := range source {
			if b == '\r' && (i+1 == len(source) || source[i+1] != '\n') {
				// PHP's positions count bare CR too. Only allocate an
				// alternate line table for actual reports on such input.
				c.lines = make(token.LineTable, 1, len(c.lines)+1)
				for j, ch := range source {
					if ch == '\n' || ch == '\r' && (j+1 == len(source) || source[j+1] != '\n') {
						c.lines = append(c.lines, j+1)
					}
				}
				break
			}
		}
	}
	line = sort.Search(len(c.lines), func(i int) bool { return c.lines[i] > offset })
	return line, 1 + utf8.RuneCount(c.file.Source[c.lines[line-1]:offset])
}
