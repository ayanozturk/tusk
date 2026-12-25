package lexer

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/token"
)

func TestLexAllCapacityAcrossDensityChanges(t *testing.T) {
	dense := strings.Repeat("$x++;", 1800)
	block := strings.Repeat("a", 512<<10)
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"sparse HTML", block},
		{"sparse comment", "<?php /*" + block + "*/"},
		{"sparse string", "<?php '" + block + "';"},
		{"sparse prefix", "<?php /*" + block + "*/" + dense},
		{"sparse suffix", "<?php " + dense[:1500] + "?>" + block},
		{"dense Unicode", "<?php " + dense + "\r\n/* ☃ */\xff"},
		{"heredoc recovery", "<?php " + dense + "\r\n<<<OPEN\r\nhello $x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.src)
			toks := LexAll(src)
			l := NewFileBytes(src)
			var want []token.Token
			for {
				tok := l.NextToken()
				want = append(want, tok)
				if tok.Type == token.T_EOF {
					break
				}
			}
			if !reflect.DeepEqual(toks, want) {
				t.Fatal("bulk and incremental token streams differ")
			}
			if !bytes.Equal([]byte(PrintTokens(toks, src)), src) {
				t.Fatal("bulk token stream does not round-trip")
			}
			if len(toks) < tokenCapacitySample && cap(toks) > tokenCapacitySample {
				t.Fatalf("sparse source reserved %d tokens for %d", cap(toks), len(toks))
			}
		})
	}
}

func TestLexAllCancellationAcrossCapacitySample(t *testing.T) {
	src := []byte("<?php " + strings.Repeat("$n++;", 2000))
	want := LexAll(src)
	for _, budget := range []int32{200, 900} {
		ctx := &nthErrCancel{Context: context.Background(), left: budget}
		toks, err := LexAllContext(ctx, src)
		if !errors.Is(err, context.Canceled) || len(toks) >= len(want) {
			t.Fatalf("budget %d did not cancel a partial stream: len=%d, err=%v", budget, len(toks), err)
		}
		if (budget < tokenCapacitySample) != (len(toks) < tokenCapacitySample) {
			t.Fatalf("budget %d unexpectedly returned %d tokens", budget, len(toks))
		}
		if !reflect.DeepEqual(toks, want[:len(toks)]) {
			t.Fatalf("budget %d: canceled tokens differ from full-stream prefix", budget)
		}
	}
}

func TestSampledTokenCapacityBounds(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name             string
		srcLen, consumed int
		want             int
	}{
		{"no progress", 1 << 20, 0, 768},
		{"sparse prefix", 1 << 20, 1 << 19, 1296},
		{"dense prefix, short tail", 4096, 512, 792},
		{"oversized dense prefix", maxInt, 512, (maxInt/8 + 16) * 3 / 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sampledTokenCapacity(tc.srcLen, tc.consumed, tc.srcLen/8+16); got != tc.want {
				t.Fatalf("read %d of %d bytes: capacity = %d, want %d", tc.consumed, tc.srcLen, got, tc.want)
			}
		})
	}
}
