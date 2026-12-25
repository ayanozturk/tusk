package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ayanozturk/tusk/analyse"
)

func TestBindingRestart(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	const src = "<?php function a(){a();}"
	projectFile(t, dir, "a.php", src)
	refresh := func() *project {
		w := rooted(t, dir)
		w.project = &project{cacheDir: cache, graph: analyse.NewProjectUsageGraph()}
		if _, err := w.projectSymbols(t.Context(), projectQuery{}); err != nil {
			t.Fatal(err)
		}
		return w.project
	}
	p := refresh()
	sum := sha256.Sum256([]byte(src))
	record, ok := p.loadRecord("a.php", sum)
	if !ok || len(record.Sites) != 1 {
		t.Fatalf("missing record: %+v", record)
	}
	q := refresh()
	if !reflect.DeepEqual(p.sites, q.sites) || !reflect.DeepEqual(p.declarations, q.declarations) {
		t.Fatal("restart changed bindings")
	}
	if err := os.WriteFile(p.cachePath("a.php"), make([]byte, 64), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.loadRecord("a.php", sum); ok {
		t.Fatal("accepted corruption")
	}
	if len(refresh().declarations) != 1 {
		t.Fatal("recovery failed")
	}
	projectFile(t, dir, "a.php", "<?php function b(){b();}")
	if refresh().declarations[0].Written != "b" {
		t.Fatal("stale disk entry")
	}
	if err := os.Remove(filepath.Join(dir, "a.php")); err != nil {
		t.Fatal(err)
	}
	if len(refresh().declarations) != 0 {
		t.Fatal("revived deleted file")
	}
}

func TestSemanticBaseline(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	w.project = &project{graph: analyse.NewProjectUsageGraph()}
	projectFile(t, dir, "a.php", "<?php class Cart {function add(){}}")
	projectFile(t, dir, "b.php", "<?php function buy(Cart $c){$c->add();}")
	check := func(missing bool) {
		result, err := w.diagnostics(t.Context(), checkInput{Input: Input{Path: "b.php"}, Project: true})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range result.Items {
			if f.Code == "Level2.MethodExistence" {
				found = true
			}
		}
		if missing != found {
			t.Fatalf("unexpected diagnostics: %+v", result)
		}
	}
	check(false)
	before := w.project.parsed["b.php"]
	projectFile(t, dir, "a.php", "<?php class Cart {function sum(){}}")
	if _, err := w.projectSymbols(t.Context(), projectQuery{}); err != nil {
		t.Fatal(err)
	}
	projectFile(t, dir, "c.php", "<?php class Other {}")
	check(true)
	if &before[0] != &w.project.parsed["b.php"][0] {
		t.Fatal("reparsed unchanged caller")
	}
	if err := os.Remove(filepath.Join(dir, "a.php")); err != nil {
		t.Fatal(err)
	}
	projectFile(t, dir, "c.php", "<?php class Cart {function add(){}}")
	check(false)
	if _, ok := w.project.parsed["a.php"]; ok {
		t.Fatal("retained removed input")
	}
}
