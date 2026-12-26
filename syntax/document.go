package syntax

import (
	"bytes"
	"errors"
	"sync"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/lexer"
	"github.com/ayanozturk/tusk/token"
)

// Document is an immutable snapshot for editors. Treat returned trees, source,
// tokens and slices as read-only. Concurrent readers may request different views.
type Document struct {
	result    *ParseResult
	ast       func() []ast.Node
	tokens    func() []token.Token
	functions sync.Map // declaration byte offset -> func() *ast.FunctionNode
}

// ParseDocument owns a copy of src. Unlike Parse, it retains only compact green
// tokens until the caller requests the positioned token stream.
func ParseDocument(src []byte) *Document {
	return newDocument(parseCompact(bytes.Clone(src)))
}

func newDocument(r *ParseResult) *Document {
	f := r.File
	f.bodies = &sync.Map{}
	return &Document{
		result: r,
		ast:    sync.OnceValue(func() []ast.Node { return LowerAST(r) }),
		tokens: sync.OnceValue(func() []token.Token { return lexer.LexAll(f.Source) }),
	}
}

// Root returns the lossless tree. Use Document.Tokens instead of Root().File.Tokens.
func (d *Document) Root() *RedNode { return d.result.File.Root }

// Diagnostics returns syntax errors for this snapshot.
func (d *Document) Diagnostics() []Diagnostic { return d.result.Diagnostics }

// Tokens lexes the owned source on first use to recover exact absolute positions.
func (d *Document) Tokens() []token.Token { return d.tokens() }

// AST lowers the file once, sharing already lowered function bodies.
func (d *Document) AST() []ast.Node { return d.ast() }

// FunctionAt lazily lowers just the innermost named function or method at a
// byte offset. Like LowerFunctionDeclNode, it excludes sibling attributes.
func (d *Document) FunctionAt(offset int) *ast.FunctionNode {
	var decl *RedNode
	for n := d.Root(); n != nil; n = childAt(n, offset) {
		if n.Kind() == KindFunctionDecl || n.Kind() == KindMethodDecl {
			decl = n
		}
	}
	if decl == nil {
		return nil
	}
	if cached, ok := d.functions.Load(decl.Offset); ok {
		return cached.(func() *ast.FunctionNode)()
	}
	load, _ := d.functions.LoadOrStore(decl.Offset, sync.OnceValue(func() *ast.FunctionNode {
		return LowerFunctionDeclNode(decl, decl.File)
	}))
	return load.(func() *ast.FunctionNode)()
}

func childAt(n *RedNode, offset int) *RedNode {
	var found *RedNode
	n.ForEachChildDesc(func(g *GreenNode, start int) bool {
		if start > offset {
			return false
		}
		if offset < start+g.width {
			found = n.bindChild(g, start)
			return false
		}
		return true
	})
	return found
}

// Edit replaces a half-open byte span and returns a new snapshot. Unchanged
// input returns the same snapshot. Invalid ranges leave the original intact.
func (d *Document) Edit(span Span, replacement []byte) (*Document, error) {
	old := d.result.File.Source
	if span.Start < 0 || span.End < span.Start || span.End > len(old) {
		return nil, errors.New("syntax: edit outside document")
	}
	if bytes.Equal(old[span.Start:span.End], replacement) {
		return d, nil
	}
	src := make([]byte, 0, len(old)-span.Len()+len(replacement))
	src = append(src, old[:span.Start]...)
	src = append(src, replacement...)
	src = append(src, old[span.End:]...)
	if len(d.Diagnostics()) == 0 {
		if root := d.reparseBody(span, src); root != nil {
			f := &File{Source: src, Lines: token.NewLineTable(src), Green: root, asciiOnly: sourceIsASCII(src)}
			BindRed(f)
			return newDocument(&ParseResult{File: f, PHPVersion: d.result.PHPVersion}), nil
		}
	}
	return newDocument(parseCompact(src)), nil
}

func findReparseableBody(root *RedNode, span Span) *RedNode {
	n := root
	for n != nil && n.Kind() != KindFunctionDecl {
		switch n.Kind() {
		case KindFile, KindNamespaceDecl, KindStatementList, KindClassDecl, KindTraitDecl, KindEnumDecl, KindMemberList:
			n = childAt(n, span.Start)
		default:
			return nil
		}
	}
	if n == nil {
		return nil
	}
	body := childAt(n, span.Start)
	if body == nil || body.Kind() != KindStatementList {
		return nil
	}
	parts := body.Green.children
	if len(parts) < 2 || parts[0].TokenType() != token.T_LBRACE || parts[len(parts)-1].TokenType() != token.T_RBRACE {
		return nil
	}
	start, end := body.Offset, body.Span().End
	if span.Start < start+parts[0].width || span.End > end-1 {
		return nil
	}
	return body
}

func replaceChildAt(parent *RedNode, target *RedNode, replacement *GreenNode) ([]*GreenNode, bool) {
	children := append([]*GreenNode(nil), parent.Green.children...)
	off := parent.Offset
	for i, c := range children {
		if off == target.Offset && c == target.Green {
			children[i] = replacement
			return children, true
		}
		off += c.Width()
	}
	return nil, false
}

// Rebuild only the ancestor path. Identical interned children can occur at
// different positions, so choose by offset, never by green identity alone.
func rebuildAncestorPath(body *RedNode, g *GreenNode) *GreenNode {
	for cur := body; cur.Parent != nil; cur = cur.Parent {
		parent := cur.Parent
		children, replaced := replaceChildAt(parent, cur, g)
		if !replaced {
			return nil
		}
		// Keep path copies outside the body allocation blocks. Otherwise retaining
		// one unchanged body can keep an entire chain of older roots alive.
		// Both braces are unchanged, so only the composite end moves.
		ancestor := *parent.Green
		ancestor.children = children
		ancestor.width += g.width - cur.Green.width
		ancestor.contentEndRel = ancestor.width
		g = &ancestor
	}
	return g
}

// Re-enter the same grammar production used by parseFunctionDecl. Limit
// descent to declaration containers so the opening brace starts in PHP mode.
func (d *Document) reparseBody(span Span, src []byte) *GreenNode {
	body := findReparseableBody(d.Root(), span)
	if body == nil {
		return nil
	}
	start, end := body.Offset, body.Span().End
	chunk := src[start : end+(len(src)-len(d.result.File.Source))]
	p := NewParser(chunk)
	if !closedBody(p.tokens) {
		return nil
	}
	g := p.parseStatementList()
	if len(p.diags) != 0 || p.i != len(p.tokens)-1 || g.width != len(chunk) {
		return nil
	}
	g = rebuildAncestorPath(body, g)
	if g == nil || g.width != len(src) {
		return nil
	}
	return g
}

// Require the untouched closing brace to terminate this exact PHP block.
// A swallowed delimiter, mode switch or unbalanced interpolation needs a
// full parse so recovery and diagnostics can see the suffix.
func closedBody(ts []token.Token) bool {
	if len(ts) < 3 || ts[0].Type != token.T_LBRACE || ts[len(ts)-2].Type != token.T_RBRACE {
		return false
	}
	depth := 0
	for i := 0; i < len(ts)-1; i++ {
		switch ts[i].Type {
		case token.T_OPEN_TAG, token.T_OPEN_TAG_WITH_ECHO, token.T_CLOSE_TAG, token.T_INLINE_HTML:
			return false
		case token.T_LBRACE, token.T_CURLY_OPEN, token.T_DOLLAR_OPEN_CURLY_BRACES:
			depth++
		case token.T_RBRACE:
			depth--
			if depth == 0 && i != len(ts)-2 {
				return false
			}
		}
	}
	return depth == 0
}

// The same green can occur at different offsets. AST positions belong to one
// snapshot and one occurrence. Never share these entries across edits.
func (f *File) functionBody(g *GreenNode, offset int) []ast.Node {
	if f.bodies == nil {
		return lowerStatementsAt(f, g, offset)
	}
	load, _ := f.bodies.LoadOrStore(offset, sync.OnceValue(func() []ast.Node { return lowerStatementsAt(f, g, offset) }))
	return load.(func() []ast.Node)()
}
