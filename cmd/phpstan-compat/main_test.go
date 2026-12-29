package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScoreUsesExactLocationAndIdentifierCrosswalk(t *testing.T) {
	engine := []diagnostic{
		{Path: "src/a.php", Line: 10, Code: "Level1.Variables"},
		{Path: "src/a.php", Line: 20, Code: "Level1.Variables"},
		{Path: "src/a.php", Line: 30, Code: "Unknown.Code"},
	}
	reference := []diagnostic{
		{Path: "src/a.php", Line: 10, Identifier: "variable.undefined"},
		{Path: "src/a.php", Line: 21, Identifier: "variable.undefined"},
	}
	crosswalk := map[int]map[string]map[string]bool{1: {"Level1.Variables": {"variable.undefined": true}}}

	got := score(1, engine, reference, crosswalk)
	if got.ExactMatches != 1 || got.EngineOnly != 2 || got.PHPStanOnly != 1 || got.UnmappedEngine != 1 {
		t.Fatalf("unexpected buckets: %#v", got)
	}
	if got.PrecisionPct != 33.33 || got.RecallPct != 50 || got.CompatibilityPct != 40 {
		t.Fatalf("unexpected percentages: %#v", got)
	}
	if len(got.EngineOnlyDetails) != 2 || got.EngineOnlyDetails[0].Code != "Level1.Variables" || len(got.PHPStanOnlyDetails) != 1 || got.PHPStanOnlyDetails[0].Identifier != "variable.undefined" {
		t.Fatalf("unexpected mismatch details: %#v", got)
	}
}

func TestNormalizePHPStanDiagnosticPathStripsTraitContext(t *testing.T) {
	root := filepath.Join("/workspace", "project")
	path := filepath.Join(root, "src", "ExampleTrait.php") + " (in context of class Example)"
	if got, want := normalizePHPStanDiagnosticPath(root, path), "src/ExampleTrait.php"; got != want {
		t.Fatalf("normalized PHPStan trait diagnostic path = %q, want %q", got, want)
	}
}

func TestFileManifestSHA256IsStableAndTracksContents(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "a.php")
	second := filepath.Join(root, "b.php")
	if err := os.WriteFile(first, []byte("<?php A;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("<?php B;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	forward, err := fileManifestSHA256(root, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	reversed, err := fileManifestSHA256(root, []string{second, first})
	if err != nil {
		t.Fatal(err)
	}
	if forward == "" || forward != reversed {
		t.Fatalf("file manifest hash should be stable across input ordering: %q != %q", forward, reversed)
	}
	if err := os.WriteFile(second, []byte("<?php changed;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := fileManifestSHA256(root, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if changed == forward {
		t.Fatal("file manifest hash did not change after a source edit")
	}
}

func TestScoreTreatsDuplicateDiagnosticsAsSeparate(t *testing.T) {
	engine := []diagnostic{{Path: "a.php", Line: 1, Code: "A"}, {Path: "a.php", Line: 1, Code: "A"}}
	reference := []diagnostic{{Path: "a.php", Line: 1, Identifier: "a"}}
	got := score(0, engine, reference, map[int]map[string]map[string]bool{0: {"A": {"a": true}}})
	if got.ExactMatches != 1 || got.EngineOnly != 1 || got.CompatibilityPct != 66.67 {
		t.Fatalf("duplicates must affect precision: %#v", got)
	}
}

func TestScoreEmptySetsAreFullyCompatible(t *testing.T) {
	got := score(0, nil, nil, nil)
	if got.CompatibilityPct != 100 || got.PrecisionPct != 100 || got.RecallPct != 100 {
		t.Fatalf("unexpected empty score: %#v", got)
	}
	if got.ReviewedCompatibilityPct != 100 || got.ReviewedPrecisionPct != 100 || got.ReviewedRecallPct != 100 {
		t.Fatalf("unexpected empty reviewed score: %#v", got)
	}
}

func TestScoreSeparatesUnreviewedPHPStanIdentifiers(t *testing.T) {
	engine := []diagnostic{{Path: "a.php", Line: 1, Code: "A"}}
	reference := []diagnostic{
		{Path: "a.php", Line: 1, Identifier: "a"},
		{Path: "a.php", Line: 1, Identifier: "symfony.service"},
	}
	crosswalk := map[int]map[string]map[string]bool{0: {"A": {"a": true}}}

	got := score(0, engine, reference, crosswalk)
	if got.ExactMatches != 1 || got.PHPStanOnlyUnreviewed != 1 || got.PHPStanOnlyReviewed != 0 {
		t.Fatalf("unexpected buckets: %#v", got)
	}
	if got.ReviewedPHPStanDiagnostics != 1 {
		t.Fatalf("unreviewed identifier counted in reviewed PHPStan diagnostics: %#v", got)
	}
	if got.CompatibilityPct != 66.67 {
		t.Fatalf("compatibility must use all PHPStan diagnostics: %#v", got)
	}
	if got.ReviewedCompatibilityPct != 100 {
		t.Fatalf("reviewed compatibility must ignore unreviewed PHPStan diagnostics: %#v", got)
	}
}

func TestReviewedF1IgnoresUnmappedEngine(t *testing.T) {
	engine := []diagnostic{
		{Path: "a.php", Line: 1, Code: "A"},
		{Path: "b.php", Line: 1, Code: "Unknown.Code"},
	}
	reference := []diagnostic{{Path: "a.php", Line: 1, Identifier: "a"}}
	crosswalk := map[int]map[string]map[string]bool{0: {"A": {"a": true}}}

	got := score(0, engine, reference, crosswalk)
	if got.ExactMatches != 1 || got.UnmappedEngine != 1 || got.EngineOnlyReviewed != 0 {
		t.Fatalf("unexpected buckets: %#v", got)
	}
	if got.PrecisionPct != 50 || got.CompatibilityPct != 66.67 {
		t.Fatalf("unmapped engine must reduce overall precision/F1: %#v", got)
	}
	if got.ReviewedPrecisionPct != 100 || got.ReviewedRecallPct != 100 || got.ReviewedCompatibilityPct != 100 {
		t.Fatalf("reviewed F1 must ignore unmapped engine diagnostics: %#v", got)
	}
}

func TestScoreUsesMaximumCompatibleMatching(t *testing.T) {
	engine := []diagnostic{{Path: "a.php", Line: 1, Code: "Broad"}, {Path: "a.php", Line: 1, Code: "Narrow"}}
	reference := []diagnostic{{Path: "a.php", Line: 1, Identifier: "x"}, {Path: "a.php", Line: 1, Identifier: "y"}}
	crosswalk := map[int]map[string]map[string]bool{0: {
		"Broad":  {"x": true, "y": true},
		"Narrow": {"x": true},
	}}
	got := score(0, engine, reference, crosswalk)
	if got.ExactMatches != 2 || got.CompatibilityPct != 100 {
		t.Fatalf("expected maximum matching, got %#v", got)
	}
}

func TestScoreUsesOnlyMappingsReviewedAtOrBelowLevel(t *testing.T) {
	engine := []diagnostic{{Path: "a.php", Line: 1, Code: "A"}}
	reference := []diagnostic{{Path: "a.php", Line: 1, Identifier: "high"}}
	crosswalk := map[int]map[string]map[string]bool{8: {"A": {"high": true}}}
	if got := score(1, engine, reference, crosswalk); got.ExactMatches != 0 || got.UnmappedEngine != 1 {
		t.Fatalf("higher-level mapping leaked into level 1: %#v", got)
	}
	if got := score(8, engine, reference, crosswalk); got.ExactMatches != 1 {
		t.Fatalf("level 8 mapping was not used: %#v", got)
	}
}

func TestLoadCrosswalkBuildsAllowedPairs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := []byte(`{"schemaVersion":1,"reference":{"tool":"PHPStan","version":"2.2.5","level":0,"configuration":"../phpstan-differential.neon"},"cases":[{"engineCodes":["A"],"phpstanIdentifiers":["a","b"]}]}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	crosswalk, sources, err := loadCrosswalk(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].SHA256 == "" || !crosswalk[0]["A"]["a"] || !crosswalk[0]["A"]["b"] {
		t.Fatalf("unexpected crosswalk: %#v %#v", crosswalk, sources)
	}
}

func TestLoadCrosswalkIgnoresEmptyCodesAndIdentifiers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := []byte(`{"schemaVersion":1,"reference":{"tool":"PHPStan","version":"2.2.5","level":0,"configuration":"../phpstan-differential.neon"},"cases":[{"id":"clean","engineCodes":[],"phpstanIdentifiers":[]},{"engineCodes":["Mapped"],"phpstanIdentifiers":["mapped.id"]}]}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	crosswalk, sources, err := loadCrosswalk(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 {
		t.Fatalf("expected one source, got %#v", sources)
	}
	if crosswalk[0][""] != nil {
		t.Fatalf("empty engine code must not create crosswalk key: %#v", crosswalk)
	}
	if !crosswalk[0]["Mapped"]["mapped.id"] {
		t.Fatalf("real pair missing from crosswalk: %#v", crosswalk)
	}
}

func TestLoadCrosswalkDefaultGlobFindsCheckedInManifests(t *testing.T) {
	crosswalk, sources, err := loadCrosswalk("testdata/diagnostic-differential*/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) < 8 {
		t.Fatalf("expected at least 8 crosswalk sources, got %d: %#v", len(sources), sources)
	}
	if crosswalk[0] == nil || !crosswalk[0]["Level0.Symbols"]["class.notFound"] {
		t.Fatalf("level 0 missing Level0.Symbols -> class.notFound: %#v", crosswalk[0])
	}
	for _, identifier := range []string{"whitespace.bom", "whitespace.fileEnd"} {
		if !crosswalk[0]["Level0.FileWhitespace"][identifier] {
			t.Fatalf("level 0 missing Level0.FileWhitespace -> %s", identifier)
		}
	}
	if len(crosswalk[0]["Level0.FileWhitespace"]) != 2 {
		t.Fatalf("unexpected file whitespace mapping: %v", crosswalk[0]["Level0.FileWhitespace"])
	}

	if crosswalk[5] == nil || !crosswalk[5]["A.ARG.TYPE"]["argument.type"] {
		t.Fatalf("level 5 missing A.ARG.TYPE -> argument.type: %#v", crosswalk[5])
	}
	for _, source := range sources {
		if source.Version != "2.4.1" {
			t.Errorf("%s has stale reference version %s", source.Path, source.Version)
		}
	}
}

func TestPHPStanMajorVersionAcceptsV2AndNewer(t *testing.T) {
	for _, version := range []string{
		"PHPStan - PHP Static Analysis Tool 2.2.5",
		"PHPStan - PHP Static Analysis Tool 2.2.16",
		"PHPStan 3.0.0",
	} {
		major, ok := phpstanMajorVersion(version)
		if !ok || major < 2 {
			t.Errorf("phpstanMajorVersion(%q) = (%d, %t), want a PHPStan v2+ version", version, major, ok)
		}
	}
}

func TestPHPStanMajorVersionRejectsOlderAndUnknownVersions(t *testing.T) {
	for _, version := range []string{
		"PHPStan - PHP Static Analysis Tool 1.12.32",
		"PHPStan development build",
	} {
		major, ok := phpstanMajorVersion(version)
		if ok && major >= 2 {
			t.Errorf("phpstanMajorVersion(%q) = (%d, %t), want a version below v2 or unknown", version, major, ok)
		}
	}
}

func TestExpandCrosswalkGlobFallsBackToModuleRoot(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := moduleRoot(".")
	if root == "" {
		t.Fatal("test must run inside module")
	}
	nested := filepath.Join(root, "testdata", "diagnostic-differential-level5")
	t.Cleanup(func() {
		_ = os.Chdir(cwd)
	})
	if err := os.Chdir(nested); err != nil {
		t.Fatal(err)
	}

	paths, err := expandCrosswalkGlob("testdata/diagnostic-differential*/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 8 {
		t.Fatalf("module-root fallback expected at least 8 manifests, got %d: %#v", len(paths), paths)
	}
}

func TestPHPStanAnalyzedFilesExtractsOnlyExistingPHPPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.php")
	if err := os.WriteFile(path, []byte("<?php"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := phpstanAnalyzedFiles(dir, "intro\n"+path+"\nmissing.php\n")
	if len(files) != 1 || !files["a.php"] {
		t.Fatalf("unexpected analyzed files: %#v", files)
	}
}

func TestPHPStanJSONStartIgnoresBracesInDebugPrefix(t *testing.T) {
	output := []byte("/project/src/{generated}.php\n{\"totals\":{},\"files\":{},\"errors\":[]}")
	start := phpstanJSONStart(output)
	if start < 0 || string(output[start:start+10]) != "{\"totals\":" {
		t.Fatalf("unexpected JSON start %d", start)
	}
}

func TestParseLevelsRejectsInvalidAndDeduplicates(t *testing.T) {
	levels, err := parseLevels("8,1,1,0")
	if err != nil {
		t.Fatal(err)
	}
	if len(levels) != 3 || levels[0] != 0 || levels[1] != 1 || levels[2] != 8 {
		t.Fatalf("unexpected levels: %#v", levels)
	}
	if _, err := parseLevels("11"); err == nil {
		t.Fatal("expected invalid level")
	}
}

func TestCrosswalkDoesNotMatchArgumentToTautologicalCondition(t *testing.T) {
	crosswalk, _, err := loadCrosswalk("testdata/diagnostic-differential*/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	engine := []diagnostic{
		{Path: "same-line.php", Line: 11, Code: "A.ARG.TYPE"},
		{Path: "same-line.php", Line: 12, Code: "A.ARG.TYPE"},
	}
	reference := []diagnostic{
		{Path: "same-line.php", Line: 11, Identifier: "booleanOr.alwaysTrue"},
		{Path: "same-line.php", Line: 11, Identifier: "identical.alwaysTrue"},
		{Path: "same-line.php", Line: 12, Identifier: "argument.type"},
	}
	for _, level := range []int{7, 8} {
		got := score(level, engine, reference, crosswalk)
		if got.ExactMatches != 1 || got.EngineOnly != 1 || got.PHPStanOnly != 2 {
			t.Fatalf("level %d matched unrelated, co-located diagnostics: %#v", level, got)
		}
	}
}

func TestLoadCrosswalkUsesExplicitPairsInsteadOfCartesianProduct(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := []byte(`{"schemaVersion":1,"reference":{"tool":"PHPStan","version":"2.4.1","level":7,"configuration":"phpstan.neon"},"cases":[
		{"id":"mixed","engineCodes":["A","B"],"phpstanIdentifiers":["a","b","referenceOnly"],"crosswalkPairs":[{"engineCode":"A","phpstanIdentifier":"a"},{"engineCode":"B","phpstanIdentifier":"b"}]},
		{"id":"no-mapping","engineCodes":["C"],"phpstanIdentifiers":["c"],"crosswalkPairs":[]},
		{"id":"legacy","engineCodes":["L"],"phpstanIdentifiers":["l1","l2"]}
	]}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	crosswalk, _, err := loadCrosswalk(path)
	if err != nil {
		t.Fatal(err)
	}
	got := crosswalk[7]
	if len(got) != 3 || len(got["A"]) != 1 || !got["A"]["a"] ||
		len(got["B"]) != 1 || !got["B"]["b"] ||
		len(got["L"]) != 2 || !got["L"]["l1"] || !got["L"]["l2"] {
		t.Fatalf("unexpected crosswalk: %#v", got)
	}
}

func TestLoadCrosswalkRejectsExplicitPairMissingFromExpectations(t *testing.T) {
	for _, pair := range []string{
		`{"engineCode":"unexpected","phpstanIdentifier":"a"}`,
		`{"engineCode":"A","phpstanIdentifier":"unexpected"}`,
		`{"engineCode":"","phpstanIdentifier":"a"}`,
	} {
		path := filepath.Join(t.TempDir(), "manifest.json")
		content := []byte(`{"schemaVersion":1,"reference":{"tool":"PHPStan","version":"2.4.1","level":7,"configuration":"phpstan.neon"},"cases":[
			{"id":"invalid","engineCodes":["A"],"phpstanIdentifiers":["a"],"crosswalkPairs":[` + pair + `]}
		]}`)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := loadCrosswalk(path); err == nil {
			t.Fatalf("accepted unreviewed pair %s", pair)
		}
	}
}
