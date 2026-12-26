package syntax

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ayanozturk/tusk/ast"
)

func checkDocument(t *testing.T, d *Document, src []byte) {
	t.Helper()
	full := Parse(src)
	if d.Root().File.Tokens != nil || Print(d.Root()) != string(src) || !reflect.DeepEqual(d.Root().Green, full.File.Green) || !reflect.DeepEqual(d.Diagnostics(), full.Diagnostics) || !reflect.DeepEqual(d.AST(), LowerAST(full)) || !reflect.DeepEqual(d.Tokens(), full.File.Tokens) {
		t.Fatalf("document differs from fresh parse for %q", src[:min(len(src), 200)])
	}
}

func TestDocumentLazy(t *testing.T) {
	src := []byte("<?php function a(){return 1;} function b(){return 1;}")
	d := ParseDocument(src)
	clear(src)
	if d.Root().File.Tokens != nil || d.FunctionAt(0) != nil {
		t.Fatal("unexpected eager tokens or declaration")
	}
	a := d.FunctionAt(17)
	if a == nil || a.Name != "a" || a != d.FunctionAt(20) || len(a.Body) != 1 {
		t.Fatal("expected cached function")
	}
	count := 0
	d.Root().File.bodies.Range(func(_, _ any) bool { count++; return true })
	if count != 1 {
		t.Fatalf("lowered %d bodies", count)
	}
	nodes := d.AST()
	toks := d.Tokens()
	if len(nodes) != 2 || nodes[0].(*ast.FunctionNode).Body[0] != a.Body[0] || nodes[0] != d.AST()[0] || &toks[0] != &d.Tokens()[0] {
		t.Fatal("missing cached view")
	}
	if b := d.FunctionAt(45); b == nil || b.Name != "b" || b.Pos.Offset == a.Pos.Offset {
		t.Fatal("shared green at different positions")
	}
	checkDocument(t, d, []byte("<?php function a(){return 1;} function b(){return 1;}"))
}

func TestDocumentEdit(t *testing.T) {
	src := "<?php namespace N { class C { function a() {return 1;} function b() {return 1;} } }"
	d := ParseDocument([]byte(src))
	offset := strings.Index(src, "1")
	other := strings.LastIndex(src, "1")
	sibling := func(doc *Document, off int) *GreenNode {
		for n := doc.Root(); n != nil; n = childAt(n, off) {
			if n.Kind() == KindFunctionDecl {
				return FunctionBody(n).Green
			}
		}
		return nil
	}
	old := sibling(d, other)
	if old == nil || old != sibling(d, offset) {
		t.Fatal("expected interned bodies")
	}
	for _, value := range []string{"42", "$x + 222", "(function(){return 3;})()", "1;\n echo \"{$变量}\"", "/*", "} function f(){", "1; ?>text<?php echo 3", "'unclosed", ""} {
		next, err := d.Edit(Span{offset, offset + 1}, []byte(value))
		if err != nil {
			t.Fatal(err)
		}
		checkDocument(t, next, []byte(src[:offset]+value+src[offset+1:]))
		if value == "42" && (sibling(next, other+1) != old || sibling(next, offset) == old) {
			t.Fatal("wrong subtree reused")
		}
	}
	checkDocument(t, d, []byte(src))
	for _, span := range []Span{{-1, 0}, {2, 1}, {0, len(src) + 1}} {
		if _, err := d.Edit(span, nil); err == nil {
			t.Fatal("accepted invalid span")
		}
	}
	if same, _ := d.Edit(Span{}, nil); same != d {
		t.Fatal("no-op edit replaced snapshot")
	}
}

func TestDocumentSequence(t *testing.T) {
	src := []byte("<?php function f(){return 1;}\nfunction g(){ return 2; }")
	d := ParseDocument(src)
	for _, change := range [][2]string{{"1", "12"}, {"return 2", "\nreturn 3"}, {"f()", "renamed()"}, {"3; }", "3;"}, {"3;", "3; }"}, {"<?php", "html<?php"}} {
		i := bytes.Index(src, []byte(change[0]))
		next, err := d.Edit(Span{i, i + len(change[0])}, []byte(change[1]))
		if err != nil {
			t.Fatal(err)
		}
		src = bytes.Replace(src, []byte(change[0]), []byte(change[1]), 1)
		checkDocument(t, next, src)
		d = next
	}
}

func TestDocumentConcurrentViews(t *testing.T) {
	src := []byte("<?php function f(){" + strings.Repeat("$a = 42; ", 400) + "return $a;}")
	d := ParseDocument(src)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			d.FunctionAt(25)
			d.AST()
			d.Tokens()
			if _, err := d.Edit(Span{24, 25}, []byte("5")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	checkDocument(t, d, src)
}

func BenchmarkDocument(b *testing.B) {
	var buf strings.Builder
	buf.WriteString("<?php class C {")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&buf, "function m%d($x){return $x + %d;}\n", i, i)
	}
	buf.WriteString("}")
	src := []byte(buf.String())
	offset := bytes.Index(src, []byte("250;"))
	d := ParseDocument(src)
	for _, tc := range []struct {
		name string
		run  func()
	}{
		{"Parse", func() { Parse(src) }},
		{"Compact", func() { ParseDocument(src) }},
		{"Edit", func() {
			if _, err := d.Edit(Span{offset, offset + 3}, []byte("251")); err != nil {
				b.Fatal(err)
			}
		}},
		{"OneMethod", func() { ParseDocument(src).FunctionAt(offset) }},
		{"FullAST", func() { ParseDocument(src).AST() }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tc.run()
			}
		})
	}
}
