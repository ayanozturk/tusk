package syntax

import (
	"sync"
	"sync/atomic"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/token"
)

// File is the red root for a parsed source file.
type File struct {
	bodies    *sync.Map // document-only cache of lowered function bodies by offset
	asciiOnly bool      // set only when the entire source is known to be ASCII
	lastLine  atomic.Int32
	Source    []byte
	Lines     token.LineTable
	Green     *GreenNode
	Tokens    []token.Token
	Root      *RedNode

	// runeColCache memoizes the last (line, byteOffsetWithinLine, runeColumn)
	// computed by positionAt, so a forward pass over many nodes on the same
	// line (e.g. lowering a huge single-line array literal) only rune-counts
	// the delta since the last call instead of re-scanning from the start of
	// the line every time. Without this, a file with N nodes packed onto one
	// very long line costs O(N^2) instead of O(N) to position (each call
	// rescans from lineStart, and lineStart never advances within the line).
	// Mutex-protected because multiple rules may query positions on the same
	// *File concurrently.
	runeColCache struct {
		mu     sync.Mutex
		valid  bool
		line   int // 0-based line the cache applies to
		offset int // byte offset within Source the cached column ends at
		col    int // 0-based rune column at `offset`
	}
}

type redChildDesc struct {
	green  *GreenNode
	offset int
}

// RedNode is a typed view over a green node with parent and absolute span.
// Absolute byte offsets live here only — never on green (R1).
type RedNode struct {
	File   *File
	Parent *RedNode
	Green  *GreenNode
	Offset int // byte offset of this node's start in File.Source
}

func (r *RedNode) Kind() Kind {
	if r == nil || r.Green == nil {
		return KindError
	}
	return r.Green.kind
}

// ChildCount returns the number of green children directly under r without
// allocating RedNode wrappers.
func (r *RedNode) ChildCount() int {
	if r == nil || r.Green == nil {
		return 0
	}
	return len(r.Green.children)
}

func (r *RedNode) Span() Span {
	if r == nil || r.Green == nil {
		return Span{}
	}
	return Span{Start: r.Offset, End: r.Offset + r.Green.width}
}

func (r *RedNode) Text() string {
	s := r.Span()
	if r.File == nil || s.Start < 0 || s.End > len(r.File.Source) || s.Start > s.End {
		return ""
	}
	return string(r.File.Source[s.Start:s.End])
}

func buildChildDescs(green *GreenNode, offset int) []redChildDesc {
	if green == nil || len(green.children) == 0 {
		return nil
	}
	out := make([]redChildDesc, 0, len(green.children))
	off := offset
	for _, g := range green.children {
		if g == nil {
			continue
		}
		out = append(out, redChildDesc{green: g, offset: off})
		off += g.width
	}
	return out
}

func (r *RedNode) Children() []*RedNode {
	if r == nil || r.Green == nil || len(r.Green.children) == 0 {
		return nil
	}
	children := r.Green.children
	nodes := make([]RedNode, len(children))
	out := make([]*RedNode, 0, len(children))
	off := r.Offset
	j := 0
	for _, g := range children {
		if g == nil {
			continue
		}
		nodes[j] = RedNode{File: r.File, Parent: r, Green: g, Offset: off}
		out = append(out, &nodes[j])
		j++
		off += g.width
	}
	return out
}

func (r *RedNode) bindChild(green *GreenNode, offset int) *RedNode {
	return &RedNode{File: r.File, Parent: r, Green: green, Offset: offset}
}

// ForEachChildDesc calls fn for each non-nil child green node and its absolute
// byte offset without allocating RedNode wrappers or descriptor slices.
// If fn returns false, iteration stops.
func (r *RedNode) ForEachChildDesc(fn func(green *GreenNode, offset int) bool) {
	if r == nil || r.Green == nil || len(r.Green.children) == 0 || fn == nil {
		return
	}
	off := r.Offset
	for _, g := range r.Green.children {
		if g == nil {
			continue
		}
		if !fn(g, off) {
			return
		}
		off += g.width
	}
}

// ForEachChild visits each child without allocating a []*RedNode slice.
// If fn returns false, iteration stops.
func (r *RedNode) ForEachChild(fn func(*RedNode) bool) {
	if r == nil || r.Green == nil || len(r.Green.children) == 0 || fn == nil {
		return
	}
	r.ForEachChildDesc(func(green *GreenNode, offset int) bool {
		child := &RedNode{File: r.File, Parent: r, Green: green, Offset: offset}
		return fn(child)
	})
}

func (r *RedNode) Child(i int) *RedNode {
	if i < 0 || r == nil || r.Green == nil || len(r.Green.children) == 0 {
		return nil
	}
	off := r.Offset
	idx := 0
	for _, g := range r.Green.children {
		if g == nil {
			continue
		}
		if idx == i {
			return &RedNode{File: r.File, Parent: r, Green: g, Offset: off}
		}
		idx++
		off += g.width
	}
	return nil
}

// Pos returns the 1-based start position of the node's content, skipping
// leading trivia so it matches classic ast.Node.GetPos() coordinates.
func (r *RedNode) Pos() ast.Position {
	start, _ := nodePos(r.File, r)
	return start
}

// EndPos returns the 1-based end position of the node's content, excluding
// trailing trivia so it matches classic ast.Node.GetEndPos() coordinates.
func (r *RedNode) EndPos() ast.Position {
	_, end := nodePos(r.File, r)
	return end
}

// Tokens returns lexer tokens under this red node with absolute positions
// reconstructed from the red offset walk (green tokens are position-independent).
func (r *RedNode) Tokens() []token.Token {
	var out []token.Token
	var walk func(*GreenNode, int)
	walk = func(green *GreenNode, offset int) {
		if green == nil {
			return
		}
		if green.IsToken() {
			tok, ok := green.Token()
			if !ok {
				return
			}
			// Place the significant token after leading trivia within this green width.
			lead := 0
			for _, tr := range tok.LeadingTrivia {
				w := tr.Width()
				if w == 0 {
					w = len(tr.Literal)
				}
				lead += w
			}
			sig := tok.Width()
			if sig == 0 && tok.Type != token.T_EOF {
				sig = len(tok.Literal)
			}
			tok.Pos = token.Position{Offset: offset + lead}
			tok.End = token.Position{Offset: offset + lead + sig}
			out = append(out, tok)
			return
		}
		off := offset
		for _, g := range green.Children() {
			if g == nil {
				continue
			}
			walk(g, off)
			off += g.Width()
		}
	}
	if r != nil && r.Green != nil {
		walk(r.Green, r.Offset)
	}
	return out
}

// BindRed builds the red root for a green file node.
func BindRed(f *File) *RedNode {
	if f == nil || f.Green == nil {
		return nil
	}
	f.Root = &RedNode{File: f, Green: f.Green, Offset: 0}
	return f.Root
}
