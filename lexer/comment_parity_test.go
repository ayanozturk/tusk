package lexer

import (
	"context"
	"reflect"
	"testing"

	"github.com/ayanozturk/tusk/token"
)

func TestCommentScanMatchesCancellableLexer(t *testing.T) {
	for _, src := range []string{
		"<?php // Café\r\n$x; # Hi\x00栄\n /** début\r\n fin */ $y;",
		"<?php // café?> crabs <?php # ??\n/**/ /***/ $z;",
		"<?php /* ⛱\n\n \xff\xe2",
		"<?php // unfinished",
		"<?php #",
		"<?php // ?><?php /** line\n",
	} {
		scan := func(ctx context.Context) []token.Token {
			l := NewFile(src)
			l.SetCancelContext(ctx)
			var tokens []token.Token
			for {
				tok := l.NextToken()
				tokens = append(tokens, tok)
				if tok.Type == token.T_EOF {
					return tokens
				}
			}
		}
		if got, want := scan(nil), scan(context.Background()); !reflect.DeepEqual(got, want) {
			t.Errorf("token or position mismatch after comment in %q\ngot:  %#v\nwant: %#v", src, got, want)
		}
	}
}
