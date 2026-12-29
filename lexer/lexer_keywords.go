package lexer

import (
	"github.com/ayanozturk/tusk/token"
)

// keywordTokenMap maps lowercase PHP keywords to their token types.
var keywordTokenMap = map[string]token.TokenType{
	"function":     token.T_FUNCTION,
	"if":           token.T_IF,
	"else":         token.T_ELSE,
	"elseif":       token.T_ELSEIF,
	"endif":        token.T_ENDIF,
	"endfor":       token.T_ENDFOR,
	"endforeach":   token.T_ENDFOREACH,
	"endwhile":     token.T_ENDWHILE,
	"endswitch":    token.T_ENDSWITCH,
	"enddeclare":   token.T_ENDDECLARE,
	"array":        token.T_ARRAY,
	"mixed":        token.T_MIXED,
	"string":       token.T_STRING, // type name soft keyword — kept as T_STRING in Zend for idents; map reserved use
	"callable":     token.T_CALLABLE,
	"true":         token.T_TRUE,
	"false":        token.T_FALSE,
	"null":         token.T_NULL,
	"class":        token.T_CLASS,
	"extends":      token.T_EXTENDS,
	"interface":    token.T_INTERFACE,
	"instanceof":   token.T_INSTANCEOF,
	"implements":   token.T_IMPLEMENTS,
	"echo":         token.T_ECHO,
	"print":        token.T_PRINT,
	"new":          token.T_NEW,
	"public":       token.T_PUBLIC,
	"private":      token.T_PRIVATE,
	"protected":    token.T_PROTECTED,
	"abstract":     token.T_ABSTRACT,
	"final":        token.T_FINAL,
	"static":       token.T_STATIC,
	"var":          token.T_VAR,
	"return":       token.T_RETURN,
	"declare":      token.T_DECLARE,
	"default":      token.T_DEFAULT,
	"enum":         token.T_ENUM,
	"match":        token.T_MATCH,
	"fn":           token.T_FN,
	"readonly":     token.T_READONLY,
	"case":         token.T_CASE,
	"trait":        token.T_TRAIT,
	"const":        token.T_CONST,
	"break":        token.T_BREAK,
	"for":          token.T_FOR,
	"foreach":      token.T_FOREACH,
	"as":           token.T_AS,
	"insteadof":    token.T_INSTEADOF,
	"while":        token.T_WHILE,
	"do":           token.T_DO,
	"switch":       token.T_SWITCH,
	"goto":         token.T_GOTO,
	"continue":     token.T_CONTINUE,
	"clone":        token.T_CLONE,
	"throw":        token.T_THROW,
	"try":          token.T_TRY,
	"catch":        token.T_CATCH,
	"finally":      token.T_FINALLY,
	"isset":        token.T_ISSET,
	"empty":        token.T_EMPTY,
	"unset":        token.T_UNSET,
	"die":          token.T_DIE,
	"exit":         token.T_EXIT,
	"include":      token.T_INCLUDE,
	"include_once": token.T_INCLUDE_ONCE,
	"require":      token.T_REQUIRE,
	"require_once": token.T_REQUIRE_ONCE,
	"global":       token.T_GLOBAL,
	"list":         token.T_LIST,
	"yield":        token.T_YIELD,
	"and":          token.T_LOGICAL_AND,
	"or":           token.T_LOGICAL_OR,
	"xor":          token.T_LOGICAL_XOR,
	"namespace":    token.T_NAMESPACE,
	"use":          token.T_USE,
	"never":        token.T_NEVER,
}

const (
	minKeywordLen = 2
	maxKeywordLen = 12
)

// LookupKeyword returns the token for ident. Kind is canonical; Literal keeps
// the original spelling (Function vs function) for rename/format.
func LookupKeyword(ident string, pos token.Position) token.Token {
	n := len(ident)
	if n < minKeywordLen || n > maxKeywordLen {
		return token.Token{Type: token.T_STRING, Literal: ident, Pos: pos}
	}
	if tokType, ok := keywordTokenMap[ident]; ok {
		return token.Token{Type: tokType, Literal: ident, Pos: pos}
	}
	var buf [maxKeywordLen]byte
	if !lowercaseASCIIKeyword(ident, &buf) {
		return token.Token{Type: token.T_STRING, Literal: ident, Pos: pos}
	}
	if tokType, ok := keywordTokenMap[string(buf[:n])]; ok {
		return token.Token{Type: tokType, Literal: ident, Pos: pos}
	}
	return token.Token{Type: token.T_STRING, Literal: ident, Pos: pos}
}

func lowercaseASCIIKeyword(ident string, buf *[maxKeywordLen]byte) bool {
	firstUpper := findFirstASCIIUpper(ident)
	if firstUpper < 0 {
		return false
	}
	copy(buf[:firstUpper], ident[:firstUpper])
	for i := firstUpper; i < len(ident); i++ {
		c := ident[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		} else if c >= 0x80 {
			return false
		}
		buf[i] = c
	}
	return true
}

func findFirstASCIIUpper(ident string) int {
	for i := 0; i < len(ident); i++ {
		c := ident[i]
		if c >= 'A' && c <= 'Z' {
			return i
		}
		if c >= 0x80 {
			return -1
		}
	}
	return -1
}
