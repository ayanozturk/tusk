package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ayanozturk/tusk/analyse"
)

func TestWatchSnapshot(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	w.project = &project{graph: analyse.NewProjectUsageGraph()}
	w.watch = newWatch()
	defer w.watch.close()
	check := func(name string) {
		t.Helper()
		got, err := w.projectSymbols(t.Context(), projectQuery{})
		if err != nil || len(got.Items) != 1 || got.Items[0].Name != name {
			t.Fatalf("want %s, got %+v, %v", name, got, err)
		}
	}
	projectFile(t, dir, "src/a.php", "<?php class A {}")
	check("A")
	first := w.project.watched
	if first == nil {
		t.Skip("inotify unavailable")
	}
	check("A")
	if w.project.watched != first {
		t.Fatal("unnecessary rescan")
	}
	projectFile(t, dir, "src/a.php", "<?php class B {}")
	check("B")
	projectFile(t, dir, "src/tmp", "<?php class C {}")
	if err := os.Rename(filepath.Join(dir, "src/tmp"), filepath.Join(dir, "src/a.php")); err != nil {
		t.Fatal(err)
	}
	check("C")
	if err := os.RemoveAll(filepath.Join(dir, "src")); err != nil {
		t.Fatal(err)
	}
	projectFile(t, dir, "new/sub/d.php", "<?php class D {}")
	check("D")
	w.watch.close()
	projectFile(t, dir, "new/sub/d.php", "<?php class E {}")
	check("E")
	prev := w.project.watched
	w.project.expires = time.Time{}
	check("E")
	if prev == w.project.watched {
		t.Fatal("expired snapshot reused")
	}
}

type incompleteWatch struct{ directoryWatch }

func (incompleteWatch) add(*os.Root, string) bool { return false }

func TestIncompleteWatch(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	w.project = &project{graph: analyse.NewProjectUsageGraph()}
	w.watch = incompleteWatch{newWatch()}
	defer w.watch.close()
	for _, name := range []string{"First", "Second"} {
		projectFile(t, dir, "a.php", "<?php class "+name+" {}")
		got, err := w.projectSymbols(t.Context(), projectQuery{})
		if err != nil || len(got.Items) != 1 || got.Items[0].Name != name || w.project.watched != nil {
			t.Fatalf("bad fallback: %v %v", got, err)
		}
	}
}

func TestWatchMatchesFreshScan(t *testing.T) {
	dir := t.TempDir()
	w := rooted(t, dir)
	w.project = &project{graph: analyse.NewProjectUsageGraph()}
	w.watch = newWatch()
	defer w.watch.close()
	projectFile(t, dir, "src/a.php", "<?php class A {}")
	projectFile(t, dir, "src/z.php", "<?php class Z {}")
	projectFile(t, dir, "m.php", "<?php function mid(){}")
	compare := func() {
		t.Helper()
		fresh := w
		fresh.watch = nil
		fresh.project = &project{graph: analyse.NewProjectUsageGraph()}
		for _, v := range []workspace{w, fresh} {
			if _, err := v.projectSymbols(t.Context(), projectQuery{}); err != nil {
				t.Fatal(err)
			}
		}
		p, q := w.project, fresh.project
		if !reflect.DeepEqual(p.hashes, q.hashes) || !reflect.DeepEqual(p.declarations, q.declarations) || !reflect.DeepEqual(p.names, q.names) || !reflect.DeepEqual(p.sites, q.sites) {
			t.Fatalf("incremental result differs: %v vs %v", p.names, q.names)
		}
	}
	compare()
	if w.project.watched == nil {
		t.Skip("inotify unavailable")
	}
	original := w.project.watched.files["src/z.php"]
	projectFile(t, dir, "src/a.php", "<?php class B {}")
	projectFile(t, dir, "src/a.php", "<?php class C {function test(){mid();}}")
	projectFile(t, dir, "src/b.PHP", "<?php class D {}")
	compare()
	if &original[0] != &w.project.watched.files["src/z.php"][0] {
		t.Fatal("reread untouched file")
	}
	if err := os.Rename(filepath.Join(dir, "src/b.PHP"), filepath.Join(dir, "b.php")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "m.php")); err != nil {
		t.Fatal(err)
	}
	compare()
	if err := os.Remove(filepath.Join(dir, "src/a.php")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("z.php", filepath.Join(dir, "src/a.php")); err != nil {
		t.Fatal(err)
	}
	compare()
	projectFile(t, dir, "bad.php", strings.Repeat("x", maxBytes+1))
	if _, err := w.projectSymbols(t.Context(), projectQuery{}); err == nil || w.project.watched != nil {
		t.Fatal("failed scan reused stale files")
	}
	projectFile(t, dir, "bad.php", "<?php class Recovered {}")
	compare()
}
