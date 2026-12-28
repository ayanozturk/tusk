package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckedInRegistryAndLedger(t *testing.T) {
	var out bytes.Buffer
	if err := run(filepath.Join("..", ".."), "", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "330 distinct enabled core rule classes") ||
		!strings.Contains(out.String(), "10 | 330 | 330 |") {
		t.Fatalf("missing exact level-10 denominator:\n%s", out.String())
	}
}
