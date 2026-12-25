package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ayanozturk/tusk/analyse"
)

func TestDiagnosticDependencies(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	p := &project{graph: analyse.NewProjectUsageGraph()}
	w.project = p
	projectFile(t, dir, "child.php", "<?php namespace Shop; class Cart extends BaseCart {}")
	projectFile(t, dir, "base.php", "<?php namespace Shop; class BaseCart {}")
	projectFile(t, dir, "buy.php", "<?php use Shop\\Cart as Basket; function buy(Basket $c){ $c->add(); }")
	in := checkInput{Input: Input{Path: "buy.php"}, Project: true}
	key := diagnosticKey{path: in.Path, level: 5}
	check := func(missing bool) *cachedDiagnostics {
		t.Helper()
		got, err := w.diagnostics(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		s, err := w.scan(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		idx, err := s.index(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want, err := checkSource(t.Context(), in, s.files[in.Path], idx, 5)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("cached %+v vs fresh %+v (%v)", got, want, err)
		}
		found := false
		for _, v := range got.Items {
			if v.Code == "Level2.MethodExistence" {
				found = true
			}
		}
		if found != missing || p.diagnostics[key] == nil {
			t.Fatalf("unexpected result %+v", got)
		}
		return p.diagnostics[key]
	}
	first := check(true)
	projectFile(t, dir, "other.php", "<?php class Other {function unrelated(){}}")
	if check(true) != first {
		t.Fatal("unrelated change invalidated caller")
	}
	projectFile(t, dir, "base.php", "<?php namespace Shop; class BaseCart {function add(){}}")
	if _, _, err := w.projectContext(t.Context(), "child.php"); err != nil {
		t.Fatal(err)
	}
	if check(false) == first {
		t.Fatal("inherited method addition missed")
	}
	if err := os.Remove(filepath.Join(dir, "base.php")); err != nil {
		t.Fatal(err)
	}
	check(true)
	projectFile(t, dir, "buy.php", "<?php function buy(){}")
	check(false)
	for _, variant := range []checkInput{
		{Input: in.Input, Project: true, Style: true},
		{Input: in.Input, Project: true, Page: Page{Limit: 1}},
		{Input: in.Input, Project: true, Level: new(2)},
	} {
		if _, err := w.diagnostics(t.Context(), variant); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.diagnostics) != 4 {
		t.Fatalf("cache options aliased: %d", len(p.diagnostics))
	}
}

func TestDiagnosticCacheBoundsAndFallback(t *testing.T) {
	p := &project{resolver: analyse.NewProjectIndex(), diagnostics: map[diagnosticKey]*cachedDiagnostics{}}
	key := diagnosticKey{path: "a.php"}
	for _, change := range []analyse.ProjectIndexChanges{
		{}, {Complete: true, FullRebuild: true}, {Complete: true, Symbols: []analyse.ExportedSymbolChange{{Name: "X"}}},
	} {
		p.diagnostics[key] = &cachedDiagnostics{}
		p.invalidateDiagnostics(nil, change, p.resolver)
		if len(p.diagnostics) != 0 {
			t.Fatal("incomplete change retained cached diagnostics")
		}
	}
	r := &dependencyResolver{names: make(map[string]struct{})}
	for i := 0; i < 2049; i++ {
		r.track(fmt.Sprint(i))
	}
	if !r.overflow {
		t.Fatal("large dependency set would be cached")
	}
}
