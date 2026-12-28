package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

type registry struct {
	Version, SourceCommit, PharSHA256, Configuration string
	PHPVersion                                       int
	Levels                                           []struct {
		Level, Classes, Instances int
		Checks                    map[string]bool
	}
	Rules []struct {
		Class            string
		InstancesByLevel []int
	}
}

type ledger struct {
	Version             string
	Entries             []entry
	LegacyExtraFindings []audit
}

type entry struct {
	Class, Status, Boundary string
	Samples                 []struct {
		Level                        int
		Case, EngineCode, Identifier string
	}
	Proofs []proof
}

type proof struct {
	File, EngineCode, EngineMessageContains, Identifier string
	Levels, Lines                                       []int
	EngineLines                                         *[]int
}

type audit struct {
	File, EngineCode string
	Lines            []int
}

type fixtureManifest struct {
	Reference struct {
		Level   int
		Version string
	}
	Cases []struct {
		ID                              string
		EngineCodes, PHPStanIdentifiers []string
	}
}

var statuses = []string{"full", "partial", "unsupported", "not-applicable", "unreviewed"}

func main() {
	root := flag.String("root", ".", "repository root")
	bin := flag.String("phpstan-bin", "", "optional pinned PHPStan 2.4.1 executable; run exact rule evidence and legacy-extra audits")
	flag.Parse()
	if err := run(*root, *bin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func readJSON(path string, out any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func manifestDir(level int) string {
	if level == 0 {
		return "diagnostic-differential"
	}
	return fmt.Sprintf("diagnostic-differential-level%d", level)
}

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
	if len(reg.Levels) != 11 || reg.Version == "" || reg.Version != ld.Version || reg.PHPVersion != 80500 {
		return fmt.Errorf("inconsistent reference registry/ledger")
	}
	rows := map[string][]int{}
	for _, rule := range reg.Rules {
		if _, exists := rows[rule.Class]; exists || rule.Class == "" || len(rule.InstancesByLevel) != 11 {
			return fmt.Errorf("invalid registry row %q", rule.Class)
		}
		for _, n := range rule.InstancesByLevel {
			if n < 0 {
				return fmt.Errorf("invalid instances for %s", rule.Class)
			}
		}
		rows[rule.Class] = rule.InstancesByLevel
	}
	entries := map[string]entry{}
	for _, item := range ld.Entries {
		instances, ok := rows[item.Class]
		if _, duplicate := entries[item.Class]; !ok || duplicate || !slices.Contains(statuses, item.Status) || item.Boundary == "" {
			return fmt.Errorf("invalid review entry %q", item.Class)
		}
		entries[item.Class] = item
		positive, negative := [11]bool{}, [11]bool{}
		for _, p := range item.Proofs {
			if p.File == "" || p.Identifier == "" || len(p.Levels) == 0 || (item.Status == "full" && (p.EngineCode == "" || (p.EngineLines != nil && !slices.Equal(*p.EngineLines, p.Lines)))) {
				return fmt.Errorf("incomplete proof for %s", item.Class)
			}
			for _, level := range p.Levels {
				if level < 0 || level > 10 || instances[level] == 0 {
					return fmt.Errorf("inactive proof level for %s", item.Class)
				}
				if len(p.Lines) > 0 {
					positive[level] = true
				} else {
					negative[level] = true
				}
			}
			if _, err := os.Stat(filepath.Join(root, p.File)); err != nil {
				return err
			}
		}
		if item.Status == "full" {
			for level, n := range instances {
				if n > 0 && (!positive[level] || !negative[level]) {
					return fmt.Errorf("full status requires positive and negative proof at every enabled level: %s level %d", item.Class, level)
				}
			}
		}
		for _, sample := range item.Samples {
			if sample.Level < 0 || sample.Level > 10 || instances[sample.Level] == 0 {
				return fmt.Errorf("inactive sample for %s", item.Class)
			}
			var m fixtureManifest
			if err := readJSON(filepath.Join(root, "testdata", manifestDir(sample.Level), "manifest.json"), &m); err != nil {
				return err
			}
			if m.Reference.Version != reg.Version || m.Reference.Level != sample.Level {
				return fmt.Errorf("mismatched fixture reference for %s", item.Class)
			}
			found := false
			for _, c := range m.Cases {
				if c.ID != sample.Case {
					continue
				}
				found = true
				if (sample.EngineCode == "" && len(c.EngineCodes) != 0) || (sample.EngineCode != "" && !slices.Contains(c.EngineCodes, sample.EngineCode)) ||
					(sample.Identifier == "" && len(c.PHPStanIdentifiers) != 0) || (sample.Identifier != "" && !slices.Contains(c.PHPStanIdentifiers, sample.Identifier)) {
					return fmt.Errorf("sample evidence mismatch: %s", sample.Case)
				}
			}
			if !found {
				return fmt.Errorf("missing fixture for %s: %s", item.Class, sample.Case)
			}
		}
	}
	fmt.Fprintf(out, "PHPStan %s / PHP %d, %d distinct enabled core rule classes\n", reg.Version, reg.PHPVersion, len(rows))
	fmt.Fprintln(out, "Level | Enabled classes | Service instances | Full | Partial | Unsupported | Not applicable | Unreviewed | Full/denominator")
	for level, expected := range reg.Levels {
		counts := map[string]int{}
		classes, instances := 0, 0
		for class, values := range rows {
			n := values[level]
			if n == 0 {
				continue
			}
			classes++
			instances += n
			status := "unreviewed"
			if item, ok := entries[class]; ok {
				status = item.Status
			}
			counts[status]++
		}
		if expected.Level != level || expected.Classes != classes || expected.Instances != instances {
			return fmt.Errorf("registry totals mismatch at level %d", level)
		}
		denominator := classes - counts["not-applicable"]
		fmt.Fprintf(out, "%d | %d | %d | %d | %d | %d | %d | %d | %d/%d\n", level, classes, instances, counts["full"], counts["partial"], counts["unsupported"], counts["not-applicable"], counts["unreviewed"], counts["full"], denominator)
	}
	fmt.Fprintln(out, "Coverage is a reviewed class inventory, not inferred from fixture counts; unknown classes remain in the denominator.")
	if bin == "" {
		fmt.Fprintln(out, "Static ledger validation only: live proof verification requires -phpstan-bin.")
		return nil
	}
	version, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(version)), " "+reg.Version) {
		return fmt.Errorf("expected PHPStan %s: %s", reg.Version, version)
	}
	verified := 0
	for _, item := range ld.Entries {
		for _, p := range item.Proofs {
			for _, level := range p.Levels {
				path := filepath.Join(root, p.File)
				engine, err := engineLines(path, &level, p.EngineCode, p.EngineMessageContains)
				if err != nil {
					return err
				}
				want := p.Lines
				if p.EngineLines != nil {
					want = *p.EngineLines
				}
				if !slices.Equal(engine, want) {
					return fmt.Errorf("%s level %d %s engine got %v want %v", item.Class, level, p.File, engine, want)
				}
				reference, err := referenceLines(root, bin, path, level, p.Identifier)
				if err != nil {
					return err
				}
				if !slices.Equal(reference, p.Lines) {
					return fmt.Errorf("%s level %d %s reference got %v want %v", item.Class, level, p.File, reference, p.Lines)
				}
				verified++
			}
		}
	}
	for _, a := range ld.LegacyExtraFindings {
		path := filepath.Join(root, a.File)
		legacy, err := engineLines(path, nil, a.EngineCode, "")
		if err != nil {
			return err
		}
		if !slices.Equal(legacy, a.Lines) {
			return fmt.Errorf("legacy extra finding changed: %s", a.File)
		}
		level := 10
		levelled, err := engineLines(path, &level, a.EngineCode, "")
		if err != nil {
			return err
		}
		ref, err := referenceLines(root, bin, path, level, "")
		if err != nil {
			return err
		}
		if len(levelled) != 0 || len(ref) != 0 {
			return fmt.Errorf("extra-finding audit needs review: %s", a.File)
		}
		verified++
	}
	fmt.Fprintf(out, "Verified %d exact rule/audit executions against pinned PHPStan; audit includes %d legacy-only extra-finding cases.\n", verified, len(ld.LegacyExtraFindings))
	return nil
}

func engineLines(path string, level *int, code, contains string) ([]int, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	nodes, parsed := syntax.ParseAndLower(content)
	if len(parsed.Diagnostics) > 0 {
		return nil, fmt.Errorf("parse errors in %s: %v", path, parsed.Diagnostics)
	}
	snap, err := analyse.NewSemanticSnapshot(map[string][]ast.Node{path: nodes}, nil)
	if err != nil {
		return nil, err
	}
	ctx := snap.NewAnalysisContext()
	ctx.AnalysisLevel = level
	ctx.Content = content
	ctx.Parsed = parsed
	var lines []int
	for _, issue := range analyse.RunAnalysisRulesWithContext(path, nodes, ctx) {
		if (code == "" || issue.Code == code) && strings.Contains(strings.ToLower(issue.Message), strings.ToLower(contains)) {
			lines = append(lines, issue.Line)
		}
	}
	sort.Ints(lines)
	return lines, nil
}

func referenceLines(root, bin, path string, level int, identifier string) ([]int, error) {
	cmd := exec.Command(bin, "analyse", "--no-progress", "--error-format=json", fmt.Sprintf("--level=%d", level), "-c", filepath.Join(root, "testdata/phpstan-differential.neon"), path)
	data, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			return nil, fmt.Errorf("PHPStan %s: %w", path, err)
		}
	}
	var report struct {
		Files map[string]struct {
			Messages []struct {
				Identifier string
				Line       int
			}
		}
		Errors []string
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	if len(report.Errors) > 0 {
		return nil, fmt.Errorf("PHPStan analysis failed: %v", report.Errors)
	}
	var lines []int
	for _, f := range report.Files {
		for _, m := range f.Messages {
			if identifier == "" || m.Identifier == identifier {
				lines = append(lines, m.Line)
			}
		}
	}
	sort.Ints(lines)
	return lines, nil
}
