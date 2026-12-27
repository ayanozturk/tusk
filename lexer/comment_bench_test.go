package lexer

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/token"
)

func BenchmarkCommentTrivia(b *testing.B) {
	const statement = "// Increment the counter for each processed item.\n" +
		"/**\n * Normalize the identifier before storing it.\n * Café identifiers are retained verbatim.\n */\n" +
		"$count += 1; # Accumulate a running total.\n"
	src := []byte("<?php\n" + strings.Repeat(statement, 96))
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		l := NewFileStream(src)
		for l.NextToken().Type != token.T_EOF {
		}
		l.Release()
	}
}
