package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeProofFixture(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProofMaterializationReusesExactSource(t *testing.T) {
	root := t.TempDir()
	const fixture = `"<?php echo 1;\n"`
	writeProofFixture(t, root, "first.json", fixture)
	writeProofFixture(t, root, "second.json", fixture)
	r := proofRun{root: root, bin: filepath.Join(root, "not-a-binary"), cache: make(map[referenceKey]map[string][]int)}
	t.Cleanup(r.close)
	first, err := r.proofPath("first.json")
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.proofPath("first.json")
	if err != nil || again != first {
		t.Fatalf("expected same path: %q %v", again, err)
	}
	second, err := r.proofPath("second.json")
	if err != nil || second == first {
		t.Fatalf("distinct fixtures must not share identity: %q %v", second, err)
	}
	content, err := os.ReadFile(first)
	if err != nil || string(content) != "<?php echo 1;\n" {
		t.Fatalf("bad decoded source: %q %v", content, err)
	}
	assertProofCacheIsolation(t, &r, first, second)
	r.close()
	if len(r.sources) != 0 || len(r.cache) != 0 {
		t.Fatal("proof state retained after cleanup")
	}
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary file retained: %v", err)
		}
	}
}

func assertProofCacheIsolation(t *testing.T, r *proofRun, first, second string) {
	t.Helper()
	r.cache[referenceKey{path: first, level: 0}] = map[string][]int{"one": {2, 2}, "two": {3}}
	for id, want := range map[string][]int{"one": {2, 2}, "two": {3}, "absent": nil} {
		got, err := r.referenceLines(first, 0, id)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("identifier %s got %v %v", id, got, err)
		}
	}
	if _, err := r.referenceLines(first, 1, "one"); err == nil {
		t.Fatal("cache must not cross level")
	}
	if _, err := r.referenceLines(second, 0, "one"); err == nil {
		t.Fatal("cache must not cross source identity")
	}
}

func TestProofMaterializationRejectsSourceDrift(t *testing.T) {
	root := t.TempDir()
	writeProofFixture(t, root, "proof.json", `"<?php echo 1;"`)
	r := proofRun{root: root}
	t.Cleanup(r.close)
	path, err := r.proofPath("proof.json")
	if err != nil {
		t.Fatal(err)
	}
	writeProofFixture(t, root, "proof.json", `"<?php echo 2;"`)
	if _, err := r.proofPath("proof.json"); err == nil {
		t.Fatal("changed original accepted")
	}
	writeProofFixture(t, root, "proof.json", `"<?php echo 1;"`)
	if err := os.WriteFile(path, []byte("<?php echo 3;"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.proofPath("proof.json"); err == nil {
		t.Fatal("changed materialization accepted")
	}
}
