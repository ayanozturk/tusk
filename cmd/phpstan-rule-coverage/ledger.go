package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type levelRows map[string][]int

func run(root, bin string, out io.Writer) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	var reg registry
	var ld ledger
	if err := readJSON(filepath.Join(root, "testdata/phpstan-rules/registry.json"), &reg); err != nil {
		return err
	}
	if err := readJSON(filepath.Join(root, "testdata/phpstan-rules/ledger.json"), &ld); err != nil {
		return err
	}
	rows, err := registryRows(reg, ld.Version)
	if err != nil {
		return err
	}
	entries, err := validateEntries(root, ld, rows)
	if err != nil {
		return err
	}
	if err := writeCoverage(reg, rows, entries, out); err != nil {
		return err
	}
	if bin == "" {
		fmt.Fprintln(out, "Static ledger validation only: live proof verification requires -phpstan-bin.")
		return nil
	}
	return verifyLive(root, bin, ld, out)
}

func registryRows(reg registry, ledgerVersion string) (levelRows, error) {
	if len(reg.Levels) != levelCount || reg.Version != referenceVersion || reg.Version != ledgerVersion ||
		reg.PHPVersion != referenceTarget || reg.SourceCommit != referenceSource || reg.PharSHA256 != referenceSHA256 {
		return nil, fmt.Errorf("inconsistent reference registry/ledger")
	}
	rows := make(levelRows, len(reg.Rules))
	for _, rule := range reg.Rules {
		if _, exists := rows[rule.Class]; exists || rule.Class == "" || len(rule.InstancesByLevel) != levelCount {
			return nil, fmt.Errorf("invalid registry row %q", rule.Class)
		}
		for _, n := range rule.InstancesByLevel {
			if n < 0 {
				return nil, fmt.Errorf("invalid instances for %s", rule.Class)
			}
		}
		rows[rule.Class] = rule.InstancesByLevel
	}
	return rows, nil
}

func validateEntries(root string, ld ledger, rows levelRows) (map[string]entry, error) {
	entries := make(map[string]entry, len(ld.Entries))
	manifests := map[int]fixtureManifest{}
	for _, item := range ld.Entries {
		instances, ok := rows[item.Class]
		if _, duplicate := entries[item.Class]; !ok || duplicate || !slices.Contains(statuses, item.Status) || item.Boundary == "" {
			return nil, fmt.Errorf("invalid review entry %q", item.Class)
		}
		if err := validateProofs(root, item, instances); err != nil {
			return nil, err
		}
		if err := validateSamples(root, ld.Version, item, instances, manifests); err != nil {
			return nil, err
		}
		entries[item.Class] = item
	}
	return entries, nil
}

type controls struct {
	positive, negative [levelCount]bool
}

func validateProofs(root string, item entry, instances []int) error {
	byIdentifier := map[string]*controls{}
	for _, p := range item.Proofs {
		if err := validateProof(root, item, p); err != nil {
			return err
		}
		checks := byIdentifier[p.Identifier]
		if checks == nil {
			checks = &controls{}
			byIdentifier[p.Identifier] = checks
		}
		if err := recordControls(item.Class, p, instances, checks); err != nil {
			return err
		}
	}
	if item.Status != fullStatus {
		return nil
	}
	return validateFullControls(item, instances, byIdentifier)
}

func validateProof(root string, item entry, p proof) error {
	if !filepath.IsLocal(p.File) || p.Identifier == "" || len(p.Levels) == 0 {
		return fmt.Errorf("incomplete proof for %s", item.Class)
	}
	if p.EnginePHPVersion != "" && p.EnginePHPVersion != "8.5" {
		return fmt.Errorf("invalid pinned engine PHP profile for %s", item.Class)
	}
	if item.Status == fullStatus && (p.EngineCode == "" || (p.EngineLines != nil && !slices.Equal(*p.EngineLines, p.Lines))) {
		return fmt.Errorf("proof for full class %s must match the reference", item.Class)
	}
	if _, err := os.Stat(filepath.Join(root, p.File)); err != nil {
		return err
	}
	return nil
}

func recordControls(class string, p proof, instances []int, checks *controls) error {
	for _, level := range p.Levels {
		if !activeAtLevel(level, instances) {
			return fmt.Errorf("inactive proof level for %s", class)
		}
		if len(p.Lines) > 0 {
			checks.positive[level] = true
		} else {
			checks.negative[level] = true
		}
	}
	return nil
}

func activeAtLevel(level int, instances []int) bool {
	return level >= 0 && level < len(instances) && instances[level] > 0
}

func validateFullControls(item entry, instances []int, byIdentifier map[string]*controls) error {
	if len(byIdentifier) == 0 {
		return fmt.Errorf("full class %s has no proof", item.Class)
	}
	for _, sample := range item.Samples {
		if sample.Identifier != "" && byIdentifier[sample.Identifier] == nil {
			return fmt.Errorf("full class %s lacks proof of mapped %s", item.Class, sample.Identifier)
		}
	}
	for identifier, checks := range byIdentifier {
		for level, n := range instances {
			if n > 0 && (!checks.positive[level] || !checks.negative[level]) {
				return fmt.Errorf("full class %s requires positive and negative proof for %s at level %d", item.Class, identifier, level)
			}
		}
	}
	return nil
}

func validateSamples(root, version string, item entry, instances []int, manifests map[int]fixtureManifest) error {
	for _, sample := range item.Samples {
		if !activeAtLevel(sample.Level, instances) {
			return fmt.Errorf("inactive sample for %s", item.Class)
		}
		m, ok := manifests[sample.Level]
		if !ok {
			if err := readJSON(filepath.Join(root, "testdata", manifestDir(sample.Level), "manifest.json"), &m); err != nil {
				return err
			}
			if m.Reference.Version != version || m.Reference.Level != sample.Level {
				return fmt.Errorf("mismatched fixture reference for %s", item.Class)
			}
			manifests[sample.Level] = m
		}
		if err := validateSample(m, sample.Case, sample.EngineCode, sample.Identifier); err != nil {
			return fmt.Errorf("%s: %w", item.Class, err)
		}
	}
	return nil
}

func validateSample(m fixtureManifest, id, code, identifier string) error {
	for _, c := range m.Cases {
		if c.ID != id {
			continue
		}
		if !matchesSample(c.EngineCodes, code) || !matchesSample(c.PHPStanIdentifiers, identifier) {
			return fmt.Errorf("sample evidence mismatch: %s", id)
		}
		return nil
	}
	return fmt.Errorf("missing fixture: %s", id)
}

func matchesSample(expected []string, value string) bool {
	if value == "" {
		return len(expected) == 0
	}
	return slices.Contains(expected, value)
}

func writeCoverage(reg registry, rows levelRows, entries map[string]entry, out io.Writer) error {
	fmt.Fprintf(out, "PHPStan %s / PHP %d, %d distinct enabled core rule classes\n", reg.Version, reg.PHPVersion, len(rows))
	fmt.Fprintln(out, "Level | Enabled classes | Service instances | Full | Partial | Unsupported | Not applicable | Unreviewed | Full/denominator")
	for level, expected := range reg.Levels {
		counts, classes, instances := countStatuses(level, rows, entries)
		if expected.Level != level || expected.Classes != classes || expected.Instances != instances {
			return fmt.Errorf("registry totals mismatch at level %d", level)
		}
		denominator := classes - counts[notApplicableStatus]
		fmt.Fprintf(out, "%d | %d | %d | %d | %d | %d | %d | %d | %d/%d\n", level, classes, instances, counts[fullStatus], counts["partial"], counts["unsupported"], counts[notApplicableStatus], counts[unreviewedStatus], counts[fullStatus], denominator)
	}
	fmt.Fprintln(out, "Coverage is a reviewed class inventory, not inferred from fixture counts; unknown classes remain in the denominator.")
	return nil
}

func countStatuses(level int, rows levelRows, entries map[string]entry) (map[string]int, int, int) {
	counts := map[string]int{}
	classes, instances := 0, 0
	for class, values := range rows {
		n := values[level]
		if n == 0 {
			continue
		}
		classes++
		instances += n
		status := unreviewedStatus
		if item, ok := entries[class]; ok {
			status = item.Status
		}
		counts[status]++
	}
	return counts, classes, instances
}

func verifyLive(root, bin string, ld ledger, out io.Writer) error {
	version, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil || strings.TrimSpace(string(version)) != "PHPStan - PHP Static Analysis Tool "+ld.Version {
		return fmt.Errorf("expected PHPStan %s: %s", ld.Version, version)
	}
	r := proofRun{root: root, bin: bin, cache: make(map[referenceKey]map[string][]int)}
	defer r.close()
	verified := 0
	for _, item := range ld.Entries {
		for _, p := range item.Proofs {
			if err := r.verifyProof(item.Class, p); err != nil {
				return err
			}
			verified += len(p.Levels)
		}
	}
	for _, a := range ld.LegacyExtraFindings {
		if err := r.verifyLegacyExtra(a); err != nil {
			return err
		}
		verified++
	}
	fmt.Fprintf(out, "Verified %d exact rule/audit executions against pinned PHPStan; audit includes %d legacy-only extra-finding cases.\n", verified, len(ld.LegacyExtraFindings))
	return nil
}

type referenceKey struct {
	path  string
	level int
}

type proofRun struct {
	root, bin string
	cache     map[referenceKey]map[string][]int
	sources   map[string]proofMaterialization
}

func (r *proofRun) referenceLines(path string, level int, identifier string) ([]int, error) {
	key := referenceKey{path: path, level: level}
	findings := r.cache[key]
	if findings == nil {
		var err error
		findings, err = referenceFindings(r.root, r.bin, path, level)
		if err != nil {
			return nil, err
		}
		r.cache[key] = findings
	}
	return findings[identifier], nil
}

func (r *proofRun) verifyProof(class string, p proof) error {
	// Each proof still independently checks its engine and reference results.
	// Identifiers on the same immutable source can share the reference analysis.
	path, err := r.proofPath(p.File)
	if err != nil {
		return err
	}
	for _, level := range p.Levels {
		if err := r.verifyProofAtLevel(class, path, p, level); err != nil {
			return err
		}
	}
	return nil
}

type proofMaterialization struct {
	path                    string
	sourceHash, contentHash [sha256.Size]byte
	cleanup                 func()
}

// A JSON proof's temporary path lives for exactly one verification run. Hash
// both checked-in bytes and decoded PHP bytes, so a repeated mapping cannot
// accidentally compare a stale reference after either source is modified.
func (r *proofRun) proofPath(file string) (string, error) {
	sourcePath := filepath.Join(r.root, file)
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		return "", err
	}
	sourceHash := sha256.Sum256(raw)
	if cached, ok := r.sources[file]; ok {
		return cached.verify(sourcePath, sourceHash)
	}
	entry, err := newProofMaterialization(sourcePath, raw, sourceHash)
	if err != nil {
		return "", err
	}
	if r.sources == nil {
		r.sources = make(map[string]proofMaterialization)
	}
	r.sources[file] = entry
	return entry.path, nil
}

func (p proofMaterialization) verify(sourcePath string, sourceHash [sha256.Size]byte) (string, error) {
	if p.sourceHash != sourceHash {
		return "", fmt.Errorf("proof source changed during verification: %s", sourcePath)
	}
	if p.path == sourcePath {
		return p.path, nil
	}
	content, err := os.ReadFile(p.path)
	if err != nil {
		return "", err
	}
	if p.contentHash != sha256.Sum256(content) {
		return "", fmt.Errorf("materialized proof changed during verification: %s", sourcePath)
	}
	return p.path, nil
}

func newProofMaterialization(sourcePath string, raw []byte, sourceHash [sha256.Size]byte) (proofMaterialization, error) {
	entry := proofMaterialization{path: sourcePath, sourceHash: sourceHash, contentHash: sourceHash}
	if filepath.Ext(sourcePath) != ".json" {
		return entry, nil
	}
	var source string
	if err := json.Unmarshal(raw, &source); err != nil {
		return proofMaterialization{}, fmt.Errorf("%s: %w", sourcePath, err)
	}
	dir, err := os.MkdirTemp("", "tusk-rule-proof-")
	if err != nil {
		return proofMaterialization{}, err
	}
	entry.cleanup = func() { _ = os.RemoveAll(dir) }
	entry.path = filepath.Join(dir, strings.TrimSuffix(filepath.Base(sourcePath), ".json")+".php")
	content := []byte(source)
	entry.contentHash = sha256.Sum256(content)
	if err := os.WriteFile(entry.path, content, 0600); err != nil {
		entry.cleanup()
		return proofMaterialization{}, err
	}
	return entry, nil
}

func (r *proofRun) close() {
	for _, entry := range r.sources {
		if entry.cleanup != nil {
			entry.cleanup()
		}
	}
	clear(r.sources)
	clear(r.cache)
}

func (r *proofRun) verifyProofAtLevel(class, path string, p proof, level int) error {
	engine, err := engineLinesForPHPVersion(path, &level, p.EngineCode, p.EngineMessageContains, p.EnginePHPVersion)
	if err != nil {
		return err
	}
	want := p.Lines
	if p.EngineLines != nil {
		want = *p.EngineLines
	}
	if !slices.Equal(engine, want) {
		return fmt.Errorf("%s level %d %s engine got %v want %v", class, level, p.File, engine, want)
	}
	ref, err := r.referenceLines(path, level, p.Identifier)
	if err != nil {
		return err
	}
	if !slices.Equal(ref, p.Lines) {
		return fmt.Errorf("%s level %d %s reference got %v want %v", class, level, p.File, ref, p.Lines)
	}
	return nil
}

func (r *proofRun) verifyLegacyExtra(a audit) error {
	path := filepath.Join(r.root, a.File)
	legacy, err := engineLines(path, nil, a.EngineCode, "")
	if err != nil {
		return err
	}
	if !slices.Equal(legacy, a.Lines) {
		return fmt.Errorf("legacy extra finding changed: %s", a.File)
	}
	level := levelCount - 1
	levelled, err := engineLines(path, &level, a.EngineCode, "")
	if err != nil {
		return err
	}
	ref, err := r.referenceLines(path, level, "")
	if err != nil {
		return err
	}
	if len(levelled) != 0 || len(ref) != 0 {
		return fmt.Errorf("extra-finding audit needs review: %s", a.File)
	}
	return nil
}
