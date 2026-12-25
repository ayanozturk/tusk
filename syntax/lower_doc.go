package syntax

import (
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/token"
)

// leadingDocFromNode mirrors classic harvestTriviaDoc / consumeCurrentDoc for a
// declaration red node: find the first significant token (skipping
// KindAttributeList), take the last T_DOC_COMMENT in its LeadingTrivia, and
// parse it via ExtractPHPDocFromComment.
func leadingDocFromNode(n *RedNode) *ast.PHPDocNode {
	if n == nil || n.Green == nil {
		return nil
	}
	foundGreen, foundOff := findFirstSignificantToken(n.Green, n.Offset)
	if foundGreen == nil {
		return nil
	}
	tok := foundGreen.token
	if tok == nil {
		return nil
	}
	literal := lastDocCommentLiteral(tok.trivia[:tok.leading])
	if literal == "" {
		return nil
	}
	doc := ast.ExtractPHPDocFromComment(literal)
	if doc == nil {
		return nil
	}
	doc.Pos = spanStart(n.File, Span{Start: foundOff, End: foundOff + foundGreen.width})
	return doc
}

// firstSignificantToken returns the first token leaf under n, skipping
// KindAttributeList children at each level. Walks green children without
// allocating intermediate RedNode wrappers; binds only the winning token
// (or returns n when n itself is the token).
func firstSignificantToken(n *RedNode) *RedNode {
	if n == nil || n.Green == nil {
		return nil
	}
	if n.Green.IsToken() {
		return n
	}
	foundGreen, foundOff := findFirstSignificantToken(n.Green, n.Offset)
	if foundGreen == nil {
		return nil
	}
	return &RedNode{File: n.File, Green: foundGreen, Offset: foundOff}
}

func findFirstSignificantToken(green *GreenNode, offset int) (*GreenNode, int) {
	if green == nil {
		return nil, 0
	}
	if green.IsToken() {
		return green, offset
	}
	off := offset
	for _, g := range green.children {
		if g == nil {
			continue
		}
		if g.Kind() == KindAttributeList {
			off += g.width
			continue
		}
		if fg, fo := findFirstSignificantToken(g, off); fg != nil {
			return fg, fo
		}
		off += g.width
	}
	return nil, 0
}

func lastDocCommentLiteral(trivia []greenTrivia) string {
	literal := ""
	for _, tr := range trivia {
		if tr.Type == token.T_DOC_COMMENT {
			literal = tr.Literal
		}
	}
	return literal
}
