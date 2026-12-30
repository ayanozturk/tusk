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
		!strings.Contains(out.String(), "10 | 330 | 330 | 4 | 19 | 1 | 0 | 306 | 4/330") {
		t.Fatalf("missing exact level-10 denominator:\n%s", out.String())
	}
}

func TestFullControlsMustCoverEveryMappedIdentifier(t *testing.T) {
	items := entry{Class: "Rule", Status: fullStatus}
	positiveAndNegative := &controls{positive: [levelCount]bool{true}, negative: [levelCount]bool{true}}
	positiveOnly := &controls{positive: [levelCount]bool{true}}
	proofs := map[string]*controls{"first": positiveAndNegative, "second": positiveOnly}
	if err := validateFullControls(items, []int{1}, proofs); err == nil || !strings.Contains(err.Error(), "second") {
		t.Fatalf("missing a second identifier's clean control was accepted: %v", err)
	}
	proofs["second"] = positiveAndNegative
	if err := validateFullControls(items, []int{1}, proofs); err != nil {
		t.Fatal(err)
	}
	if err := validateFullControls(items, []int{1, 1}, proofs); err == nil {
		t.Fatal("missing an active level was accepted")
	}
}

func TestParseProbePreservesServiceMultiplicity(t *testing.T) {
	const class = `PHPStan\Rules\Whitespace\FileWhitespaceRule`
	in := strings.NewReader("class\t" + class + "\ncheck\tflag\tfalse\nclass\t" + class + "\n")
	got, level, err := parseProbeOutput(3, in)
	if err != nil || got[class] != 2 || level.Level != 3 || level.Classes != 1 || level.Instances != 2 || level.Checks["flag"] {
		t.Fatalf("bad inventory: %v %v %v", got, level, err)
	}
}

func TestParseProbeRejectsMalformedRecords(t *testing.T) {
	for _, input := range []string{
		"",
		"class\tNonRule\n",
		"check\tflag\t1\n",
		"check\tflag\ttrue\ncheck\tflag\tfalse\n",
	} {
		if _, _, err := parseProbeOutput(0, strings.NewReader(input)); err == nil {
			t.Fatalf("malformed probe output accepted: %q", input)
		}
	}
}
