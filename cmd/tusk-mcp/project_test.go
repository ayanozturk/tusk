package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func projectFile(t *testing.T, root, name, src string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
}
func rooted(t *testing.T, dir string) workspace {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return workspace{root: root}
}
func hasMethodExistenceDiag(ds list[finding]) bool {
	for _, d := range ds.Items {
		if d.Code == "Level2.MethodExistence" {
			return true
		}
	}
	return false
}

func assertNavigationQueries(t *testing.T, c *mcp.ClientSession, caller string, alias map[string]any) {
	t.Helper()
	var symbols, refs, defs list[location]
	call(t, c, "project_symbols", map[string]any{"query": `shop\cart::ADD`}, &symbols)
	if symbols.Total != 1 || symbols.Items[0].Resolved != `Shop\Cart::add` {
		t.Fatal(symbols)
	}
	method := symbols.Items[0]
	call(t, c, "references", map[string]any{"path": method.Path, "offset": method.Start}, &refs)
	if refs.Total != 1 || refs.Items[0].Path != "buy.php" || refs.Items[0].Start != strings.Index(caller, "add") {
		t.Fatal(refs)
	}
	call(t, c, "definition", map[string]any{"path": "buy.php", "offset": refs.Items[0].Start}, &defs)
	if defs.Total != 1 || defs.Items[0] != method {
		t.Fatal(defs)
	}
	call(t, c, "definition", alias, &defs)
	if defs.Total != 1 || defs.Items[0].Path != "src/Cart.php" || defs.Items[0].Resolved != `Shop\Cart` {
		t.Fatal(defs)
	}
	call(t, c, "references", alias, &refs)
	if refs.Total != 2 || refs.Items[0].Start >= refs.Items[1].Start {
		t.Fatal(refs)
	}
	call(t, c, "definition", map[string]any{"path": "../buy.php", "offset": 0}, nil)
	call(t, c, "definition", map[string]any{"path": "buy.php", "offset": strings.LastIndex(caller, "Basket") + 6}, nil)
}

func assertNavigationInvalidation(t *testing.T, c *mcp.ClientSession, dir, cart, caller string, alias map[string]any) {
	t.Helper()
	// Equal-length, same-mtime replacement must invalidate both indexes.
	path := filepath.Join(dir, "src/Cart.php")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var ds list[finding]
	var defs list[location]
	opts := map[string]any{"path": "buy.php", "project": true}
	call(t, c, "diagnostics", opts, &ds)
	if hasMethodExistenceDiag(ds) {
		t.Fatal(ds)
	}
	projectFile(t, dir, "src/Cart.php", strings.Replace(cart, "add", "sum", 1))
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	call(t, c, "diagnostics", opts, &ds)
	if !hasMethodExistenceDiag(ds) {
		t.Fatalf("missing updated diagnostic: %+v", ds)
	}
	call(t, c, "definition", map[string]any{"path": "buy.php", "offset": strings.Index(caller, "add")}, &defs)
	if defs.Total != 0 {
		t.Fatal(defs)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	call(t, c, "definition", alias, &defs)
	if defs.Total != 0 {
		t.Fatal(defs)
	}
	projectFile(t, dir, "new.php", cart)
	call(t, c, "definition", alias, &defs)
	if defs.Total != 1 || defs.Items[0].Path != "new.php" {
		t.Fatal(defs)
	}
}

func TestProjectNavigation(t *testing.T) {
	dir := t.TempDir()
	const cart = "<?php namespace Shop; class Cart { public function add(){} }"
	const caller = "<?php namespace Api; use Shop\\Cart as Basket; function buy(Basket $c){$c->add();}"
	projectFile(t, dir, "src/Cart.php", cart)
	projectFile(t, dir, "buy.php", caller)
	projectFile(t, dir, "other.php", "<?php namespace Shop; class Other {public function add() { $this->add(); }}")
	projectFile(t, dir, "unrelated.php", "<?php namespace Elsewhere; class Cart {}")
	for _, skip := range []string{"vendor", "node_modules", ".hidden"} {
		projectFile(t, dir, skip+"/Cart.php", cart)
	}
	c := connect(t, rooted(t, dir))
	tools, err := c.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 16 {
		t.Fatalf("discovery: %v %v", tools, err)
	}
	alias := map[string]any{"path": "buy.php", "offset": strings.LastIndex(caller, "Basket")}
	assertNavigationQueries(t, c, caller, alias)
	assertNavigationInvalidation(t, c, dir, cart, caller, alias)
}

func TestProjectCacheIsolation(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	w.project = &project{graph: analyse.NewProjectUsageGraph()}
	projectFile(t, dir, "a.php", "<?php class A {}")
	projectFile(t, dir, "b.php", "<?php class B {}")
	if _, err := w.projectSymbols(t.Context(), projectQuery{}); err != nil {
		t.Fatal(err)
	}
	before := w.project.hashes["a.php"]
	projectFile(t, dir, "a.php", "<?php class C {}")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.projectSymbols(ctx, projectQuery{}); err == nil {
		t.Fatal("cancelled scan succeeded")
	}
	if w.project.hashes["a.php"] != before {
		t.Fatal("cancelled request modified cache")
	}
	projectFile(t, dir, "bad.php", strings.Repeat("x", maxBytes+1))
	if _, err := w.projectSymbols(t.Context(), projectQuery{}); err == nil {
		t.Fatal("accepted partial scan")
	}
	if w.project.hashes["a.php"] != before {
		t.Fatal("failed request modified cache")
	}
}
