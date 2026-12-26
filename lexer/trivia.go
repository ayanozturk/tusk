package lexer

import (
	"sync"

	"github.com/ayanozturk/tusk/token"
)

const (
	triviaArenaSlabSize = 128 // 128 * 128B = 16 KB (fits in lock-free mcache)
	triviaArenaMaxSlabs = 32  // cap retained trivia memory per pooled worker (~512 KB)
)

type triviaArena struct {
	slabs [][]token.Token
	idx   int
}

var triviaArenaPool = sync.Pool{
	New: func() any {
		return &triviaArena{}
	},
}

func acquireTriviaArena() *triviaArena {
	return triviaArenaPool.Get().(*triviaArena)
}

func (a *triviaArena) nextSlab() []token.Token {
	if a.idx < len(a.slabs) {
		s := a.slabs[a.idx]
		a.idx++
		return s[:0]
	}
	s := make([]token.Token, triviaArenaSlabSize)
	a.slabs = append(a.slabs, s)
	a.idx++
	return s[:0]
}

func (a *triviaArena) release() {
	if len(a.slabs) > triviaArenaMaxSlabs {
		clear(a.slabs[triviaArenaMaxSlabs:])
		a.slabs = a.slabs[:triviaArenaMaxSlabs]
	}
	for i := 0; i < min(a.idx, len(a.slabs)); i++ {
		clear(a.slabs[i])
	}
	a.idx = 0
	triviaArenaPool.Put(a)
}

// collectLeadingTrivia scans whitespace and comments and returns them as trivia
// tokens. Significant tokens keep these attached on LeadingTrivia so the
// parser never sees T_WHITESPACE / T_COMMENT / T_DOC_COMMENT as lookahead.
func (l *Lexer) collectLeadingTrivia() []token.Token {
	var trivia []token.Token
	if l.bulk {
		trivia = l.triviaBlock[:0]
	}
	for !l.atEOF() {
		tr, ok := l.nextTriviaToken()
		if !ok {
			break
		}
		trivia = l.ensureTriviaCapacity(trivia)
		trivia = append(trivia, tr)
	}
	if len(trivia) == 0 {
		return nil
	}
	if l.bulk {
		l.triviaBlock = trivia[len(trivia):cap(trivia)]
	}
	return trivia[:len(trivia):len(trivia)]
}

func (l *Lexer) nextTriviaToken() (token.Token, bool) {
	switch {
	case l.char == ' ' || l.char == '\t' || l.char == '\n' || l.char == '\r':
		return l.lexWhitespaceTrivia(), true
	case l.char == '/' && (l.peekChar() == '/' || l.peekChar() == '*'):
		return l.lexCommentTrivia(), true
	case l.char == '#' && l.peekChar() != '[':
		return l.lexHashCommentTrivia(), true
	default:
		return token.Token{}, false
	}
}

func (l *Lexer) ensureTriviaCapacity(trivia []token.Token) []token.Token {
	if !l.bulk || cap(trivia) != 0 {
		return trivia
	}
	if l.triviaArena != nil {
		return l.triviaArena.nextSlab()
	}
	return make([]token.Token, 0, 32)
}

func (l *Lexer) lexWhitespaceTrivia() token.Token {
	pos := token.Position{Line: l.line, Column: l.column, Offset: l.pos}
	start := l.pos
	for l.char == ' ' || l.char == '\t' || l.char == '\n' || l.char == '\r' {
		l.readChar()
	}
	lit := l.text(start, l.pos)
	return token.Token{
		Type:    token.T_WHITESPACE,
		Literal: lit,
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
}

func (l *Lexer) lexCommentTrivia() token.Token {
	pos := token.Position{Line: l.line, Column: l.column, Offset: l.pos}
	commentStart := l.pos
	l.readChar() // '/'
	if l.char == '/' {
		lit := l.readLineComment(commentStart)
		return token.Token{
			Type:    token.T_COMMENT,
			Literal: lit,
			Pos:     pos,
			End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
		}
	}
	// block comment — l.char is '*'
	typ := token.T_COMMENT
	if l.peekChar() == '*' {
		// Zend: /**/ is a normal comment. Only promote to doc when the
		// second '*' is not immediately followed by the closer '/'.
		// Pre-consuming the second '*' before readBlockComment would leave
		// char on the closing '/' of /**/ and swallow the rest of the file.
		if l.readPos+1 >= len(l.input) || l.input[l.readPos+1] != '/' {
			l.readChar() // second '*'
			typ = token.T_DOC_COMMENT
		}
	}
	lit := l.readBlockComment(commentStart)
	// PHP treats /**/ as a normal comment, not a doc comment.
	if typ == token.T_DOC_COMMENT && lit == "/**/" {
		typ = token.T_COMMENT
	}
	return token.Token{
		Type:    typ,
		Literal: lit,
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
}

func (l *Lexer) lexHashCommentTrivia() token.Token {
	pos := token.Position{Line: l.line, Column: l.column, Offset: l.pos}
	lit := l.readHashComment()
	return token.Token{
		Type:    token.T_COMMENT,
		Literal: lit,
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
}
