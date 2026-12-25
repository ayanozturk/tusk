package main

import (
	"strings"
	"testing"
)

func TestSemanticSearch(t *testing.T) {
	dir := t.TempDir()
	projectFile(t, dir, "a.php", `<?php namespace Contracts; interface Store {} interface Extended extends Store {}`)
	const impl = `<?php namespace Shop; use Contracts\Extended as Backend;
 class Base implements Backend {function put(string $s, int $i): bool {return true;}}
 class Child extends Base {function ping(): bool {return false;}}
 function free(string $s): bool {return true;}`
	projectFile(t, dir, "b.php", impl)
	projectFile(t, dir, "c.php", `<?php namespace Other; interface Store {} class Box implements Store {}`)
	c := connect(t, rooted(t, dir))
	type args = map[string]any
	search := func(a args, n int) list[searchHit] {
		t.Helper()
		var got list[searchHit]
		call(t, c, "search", a, &got)
		if got.Total != n {
			t.Fatalf("%v want %d got %+v", a, n, got)
		}
		return got
	}
	iface := `\contracts\Store`
	got := search(args{"implements": iface, "limit": 1, "skip": 1}, 2)
	if len(got.Items) != 1 || got.Items[0].Resolved != `Shop\Child` {
		t.Fatal(got)
	}
	search(args{"extends": `Shop\Base`}, 1)
	search(args{"extends": `Contracts\Store`, "kind": "interface"}, 1)
	search(args{"parameterType": "STRING", "returnType": "bool"}, 2)
	search(args{"kind": "function", "parameterTypes": []string{"string"}}, 1)
	search(args{"implements": iface, "parameterTypes": []string{}}, 1)
	search(args{"parameterTypes": []string{"int", "string"}}, 0)
	got = search(args{"kind": "method", "implements": iface, "parameterTypes": []string{"string", "int"}}, 1)
	hit := got.Items[0]
	if hit.Name != "put" || hit.ReturnType != "bool" || len(hit.ParameterTypes) != 2 {
		t.Fatal(hit)
	}
	var detail contextResult
	call(t, c, "context", args{"path": hit.Path, "offset": hit.Start}, &detail)
	if detail.Symbol.Resolved != hit.Resolved {
		t.Fatal(detail)
	}
	projectFile(t, dir, "b.php", strings.Replace(impl, " implements Backend", "", 1))
	search(args{"implements": iface}, 0)
	call(t, c, "search", args{"kind": "invalid"}, nil)
	call(t, c, "search", args{"skip": -1}, nil)
}

func TestSearchCycleAndTypeAliases(t *testing.T) {
	dir := t.TempDir()
	projectFile(t, dir, "types.php", `<?php namespace Shop;
 use Contracts\Product as Item;
 class First extends Second {}
 class Second extends First {}
 class Catalog {
 public function load(Item $input): Item {return $input;}
 public function emptyList(): array {return [];}
 }`)
	c := connect(t, rooted(t, dir))
	var got list[searchHit]
	call(t, c, "search", map[string]any{"extends": `Shop\First`}, &got)
	if got.Total != 1 || got.Items[0].Name != "Second" {
		t.Fatal(got)
	}
	call(t, c, "search", map[string]any{"parameterType": `Contracts\Product`, "returnType": `Contracts\Product`}, &got)
	if got.Total != 1 || got.Items[0].Name != "load" {
		t.Fatal(got)
	}
}
