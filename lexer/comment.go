package lexer

import (
	"bytes"
	"unicode/utf8"
)

// readLineComment slices the line comment directly from input (zero allocation).
// Called with l.char at the second '/'.
func (l *Lexer) readLineComment(commentStart int) string {
	l.readChar()
	l.skipLineComment()
	return l.text(commentStart, l.pos)
}

// readHashComment slices the hash comment directly from input (zero allocation).
// Called with l.char at '#'.
func (l *Lexer) readHashComment() string {
	commentStart := l.pos
	l.readChar()
	l.skipLineComment()
	return l.text(commentStart, l.pos)
}

// skipLineComment leaves a newline or PHP close tag unconsumed.
func (l *Lexer) skipLineComment() {
	if l.ctx == nil {
		input := l.input
		end := l.pos
		for end < len(input) {
			c := input[end]
			if c == '\n' || c == '?' && end+1 < len(input) && input[end+1] == '>' {
				break
			}
			end++
		}
		if end != l.pos {
			l.advanceCommentBody(input[l.pos:end])
		}
		return
	}
	for !l.atEOF() && l.char != '\n' {
		if l.checkCancel() || l.char == '?' && l.peekChar() == '>' {
			break
		}
		l.readChar()
	}
}

// readBlockComment slices the block comment directly from input (zero allocation).
// Called with l.char at the first (or second, for /**) '*'.
func (l *Lexer) readBlockComment(commentStart int) string {
	l.readChar()
	l.skipBlockCommentBody()
	return l.text(commentStart, l.pos)
}

func (l *Lexer) skipBlockCommentBody() {
	if l.ctx == nil {
		body := l.input[l.pos:]
		if closeComment := bytes.Index(body, []byte("*/")); closeComment >= 0 {
			body = body[:closeComment+2]
		}
		if len(body) != 0 {
			l.advanceCommentBody(body)
		}
		return
	}
	for !l.atEOF() {
		if l.checkCancel() {
			return
		}
		if l.char == '*' && l.peekChar() == '/' {
			l.readChar()
			l.readChar()
			return
		}
		l.readChar()
	}
}

// advanceCommentBody consumes a nonempty source span ending at a rune
// boundary. Columns count decoded runes, including invalid UTF-8 bytes.
// Load the following rune through readChar to keep EOF and lookahead aligned.
func (l *Lexer) advanceCommentBody(body []byte) {
	if lastNewline := bytes.LastIndexByte(body, '\n'); lastNewline >= 0 {
		l.line += bytes.Count(body[:lastNewline+1], []byte{'\n'})
		l.column = utf8.RuneCount(body[lastNewline+1:])
	} else {
		l.column += utf8.RuneCount(body) - 1
	}
	l.char = 0
	l.readPos = l.pos + len(body)
	l.readChar()
}
