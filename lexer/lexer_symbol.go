package lexer

import (
	"github.com/ayanozturk/tusk/token"
)

func (l *Lexer) lexPlus(pos token.Position) token.Token {
	if l.peekChar() == '+' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_INC, Literal: "++", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_PLUS_EQUAL, Literal: "+=", Pos: pos}
	}
	tok := token.Token{Type: token.T_PLUS, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexMinus(pos token.Position) token.Token {
	if l.peekChar() == '-' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_DEC, Literal: "--", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_MINUS_EQUAL, Literal: "-=", Pos: pos}
	}
	if l.peekChar() == '>' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_OBJECT_OPERATOR, Literal: "->", Pos: pos}
	}
	tok := token.Token{Type: token.T_MINUS, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexAsterisk(pos token.Position) token.Token {
	if l.peekChar() == '*' {
		l.readChar()
		if l.peekChar() == '=' {
			l.readChar()
			l.readChar()
			return token.Token{Type: token.T_POW_EQUAL, Literal: "**=", Pos: pos}
		}
		l.readChar()
		return token.Token{Type: token.T_POW, Literal: "**", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_MUL_EQUAL, Literal: "*=", Pos: pos}
	}
	tok := token.Token{Type: token.T_MULTIPLY, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexPipe(pos token.Position) token.Token {
	if l.peekChar() == '|' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_BOOLEAN_OR, Literal: "||", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_OR_EQUAL, Literal: "|=", Pos: pos}
	}
	tok := token.Token{Type: token.T_PIPE, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexAmpersand(pos token.Position) token.Token {
	if l.peekChar() == '&' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_BOOLEAN_AND, Literal: "&&", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_AND_EQUAL, Literal: "&=", Pos: pos}
	}
	tok := token.Token{Type: token.T_AMPERSAND, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexCaret(pos token.Position) token.Token {
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_XOR_EQUAL, Literal: "^=", Pos: pos}
	}
	tok := token.Token{Type: token.T_CARET, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexGreater(pos token.Position) token.Token {
	if l.peekChar() == '>' {
		l.readChar()
		if l.peekChar() == '=' {
			l.readChar()
			l.readChar()
			return token.Token{Type: token.T_SR_EQUAL, Literal: ">>=", Pos: pos}
		}
		l.readChar()
		return token.Token{Type: token.T_SR, Literal: ">>", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_IS_GREATER_OR_EQUAL, Literal: ">=", Pos: pos}
	}
	tok := token.Token{Type: token.T_IS_GREATER, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexDollar(pos token.Position) token.Token {
	l.readChar()
	if isLetter(l.char) {
		l.skipIdentifier()
		return token.Token{Type: token.T_VARIABLE, Literal: l.text(pos.Offset, l.pos), Pos: pos}
	}
	if l.char == '{' {
		// "${" introduces a variable-variable / dynamic property name,
		// e.g. `self::${$type . '_id'}`.
		l.readChar()
		return token.Token{Type: token.T_DOLLAR_OPEN_CURLY_BRACES, Literal: "${", Pos: pos}
	}
	return token.Token{Type: token.T_ILLEGAL, Literal: "$", Pos: pos}
}

func (l *Lexer) lexDot(pos token.Position) token.Token {
	if l.peekChar() == '.' && l.readPos+1 < len(l.input) && l.input[l.readPos+1] == '.' {
		l.readChar()
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_ELLIPSIS, Literal: "...", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_CONCAT_EQUAL, Literal: ".=", Pos: pos}
	}
	tok := token.Token{Type: token.T_DOT, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexDoubleQuote(pos token.Position) token.Token {
	if tok, ok := l.commitConstantDoubleQuote(pos); ok {
		return tok
	}
	// Interpolating string: emit opening quote; body + closing quote follow
	// incrementally via queueEncapsedStep on subsequent NextToken calls.
	l.readChar() // consume "
	open := token.Token{
		Type:    token.T_CONSTANT_STRING,
		Literal: "\"",
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
	l.encapsed = encapsedDoubleQuote
	l.heredocLabel = ""
	l.heredocNowdoc = false
	return open
}

func (l *Lexer) lexBacktick(pos token.Position) token.Token {
	l.readChar() // consume `
	open := token.Token{
		Type:    token.T_CONSTANT_STRING,
		Literal: "`",
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
	l.encapsed = encapsedBacktick
	l.heredocLabel = ""
	l.heredocNowdoc = false
	return open
}

func (l *Lexer) lexSingleQuote(pos token.Position) token.Token {
	start := l.pos
	l.readChar() // opening '
	for !l.atEOF() && l.char != '\'' {
		if l.checkCancel() {
			break
		}
		if l.char == '\\' {
			l.readChar()
			if !l.atEOF() {
				l.readChar()
			}
			continue
		}
		l.readChar()
	}
	if l.char == '\'' {
		l.readChar()
	}
	lit := l.text(start, l.pos)
	// PHP token_get_all uses T_CONSTANT_ENCAPSED_STRING for both quote styles.
	return token.Token{
		Type:    token.T_CONSTANT_ENCAPSED_STRING,
		Literal: lit,
		Pos:     pos,
		End:     token.Position{Line: l.line, Column: l.column, Offset: l.pos},
	}
}

func (l *Lexer) lexBackslash(pos token.Position) token.Token {
	if l.inStringMode() {
		tok := token.Token{Type: token.T_BACKSLASH, Literal: asciiString(l.char), Pos: pos}
		l.readChar()
		return tok
	}
	if isIdentifierStart(l.peekChar()) {
		tok := token.Token{Type: token.T_NS_SEPARATOR, Literal: asciiString(l.char), Pos: pos}
		l.readChar()
		return tok
	}
	tok := token.Token{Type: token.T_BACKSLASH, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexColon(pos token.Position) token.Token {
	if l.peekChar() == ':' {
		l.readChar()
		l.readChar()
		// Note: "class" after "::" (e.g. Foo::class) is intentionally NOT
		// merged into a single token here; it is left to be lexed as its own
		// T_CLASS keyword token on the next call, which the parser already
		// handles at every "::"-followed-by-constant-name call site. This
		// also avoids misinterpreting "::$var"/"::$$var" (static property
		// access) as the start of a "class" constant fetch.
		return token.Token{Type: token.T_DOUBLE_COLON, Literal: "::", Pos: pos}
	}
	tok := token.Token{Type: token.T_COLON, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexSingleChar(t token.TokenType, pos token.Position) token.Token {
	tok := token.Token{Type: t, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexSlash(pos token.Position) token.Token {
	// Comments are collected as leading trivia in scanToken; '/' here is only division.
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_DIV_EQUAL, Literal: "/=", Pos: pos}
	}
	tok := token.Token{Type: token.T_DIVIDE, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexPercent(pos token.Position) token.Token {
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_MOD_EQUAL, Literal: "%=", Pos: pos}
	}
	tok := token.Token{Type: token.T_MODULO, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexLess(pos token.Position) token.Token {
	if l.peekChar() == '=' && l.readPos+1 < len(l.input) && l.input[l.readPos+1] == '>' {
		l.readChar()
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_SPACESHIP, Literal: "<=>", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_IS_SMALLER_OR_EQUAL, Literal: "<=", Pos: pos}
	}
	if l.peekChar() == '<' {
		if l.readPos+1 < len(l.input) && l.input[l.readPos+1] == '<' {
			l.queueHeredocTokens(pos)
			return l.nextHeredocToken()
		}
		if l.readPos+1 < len(l.input) && l.input[l.readPos+1] == '=' {
			l.readChar()
			l.readChar()
			l.readChar()
			return token.Token{Type: token.T_SL_EQUAL, Literal: "<<=", Pos: pos}
		}
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_SL, Literal: "<<", Pos: pos}
	}
	if l.peekChar() == '?' {
		l.readChar()
		if l.peekChar() == 'p' || l.peekChar() == 'P' {
			l.readChar()
			if l.peekChar() == 'h' || l.peekChar() == 'H' {
				l.readChar()
				if l.peekChar() == 'p' || l.peekChar() == 'P' {
					l.readChar()
					l.readChar()
					return token.Token{Type: token.T_OPEN_TAG, Literal: "<?php", Pos: pos}
				}
			}
		} else if l.peekChar() == '=' {
			// "<?=" is T_OPEN_TAG_WITH_ECHO (Zend), same as lexOpenTag.
			l.readChar()
			l.readChar()
			return token.Token{Type: token.T_OPEN_TAG_WITH_ECHO, Literal: "<?=", Pos: pos}
		}
		tok := token.Token{Type: token.T_IS_SMALLER, Literal: asciiString(l.char), Pos: pos}
		l.readChar()
		return tok
	}
	if l.peekChar() == '>' {
		// "<>" is a deprecated alias for "!=".
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_IS_NOT_EQUAL, Literal: "<>", Pos: pos}
	}
	tok := token.Token{Type: token.T_IS_SMALLER, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexEquals(pos token.Position) token.Token {
	if l.peekChar() == '=' && l.readPos+1 < len(l.input) && l.input[l.readPos+1] == '=' {
		l.readChar()
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_IS_IDENTICAL, Literal: "===", Pos: pos}
	}
	if l.peekChar() == '=' {
		l.readChar()
		l.readChar()
		return token.Token{Type: token.T_IS_EQUAL, Literal: "==", Pos: pos}
	}
	if l.peekChar() == '>' {
		l.readChar()
		tok := token.Token{Type: token.T_DOUBLE_ARROW, Literal: "=>", Pos: pos}
		l.readChar()
		return tok
	}
	tok := token.Token{Type: token.T_ASSIGN, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}

func (l *Lexer) lexBang(pos token.Position) token.Token {
	if l.peekChar() == '=' {
		l.readChar()
		if l.peekChar() == '=' {
			l.readChar()
			l.readChar()
			return token.Token{Type: token.T_IS_NOT_IDENTICAL, Literal: "!==", Pos: pos}
		}
		l.readChar()
		return token.Token{Type: token.T_IS_NOT_EQUAL, Literal: "!=", Pos: pos}
	}
	tok := token.Token{Type: token.T_NOT, Literal: asciiString(l.char), Pos: pos}
	l.readChar()
	return tok
}
