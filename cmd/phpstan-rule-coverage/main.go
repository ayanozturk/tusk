package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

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
	EnginePHPVersion                                    string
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

const (
	fullStatus          = "full"
	notApplicableStatus = "not-applicable"
	unreviewedStatus    = "unreviewed"
)

var statuses = []string{fullStatus, "partial", "unsupported", notApplicableStatus, unreviewedStatus}

func main() {
	root := flag.String("root", ".", "repository root")
	bin := flag.String("phpstan-bin", "", "optional pinned PHPStan 2.4.1 executable; run exact rule evidence and legacy-extra audits")
	phar := flag.String("registry-phar", "", "regenerate the registry using the checksum-pinned official PHAR")
	php := flag.String("php", "php", "PHP interpreter for -registry-phar")
	flag.Parse()
	var err error
	if *phar != "" {
		err = generateRegistry(*root, *php, *phar, os.Stdout)
	} else {
		err = run(*root, *bin, os.Stdout)
	}
	if err != nil {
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

func engineLines(path string, level *int, code, contains string) ([]int, error) {
	return engineLinesForPHPVersion(path, level, code, contains, "")
}

func engineLinesForPHPVersion(path string, level *int, code, contains, version string) ([]int, error) {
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
	ctx.PHPVersion = version
	ctx.Content = content
	ctx.Parsed = parsed
	needle := strings.ToLower(contains)
	var lines []int
	for _, issue := range analyse.RunAnalysisRulesWithContext(path, nodes, ctx) {
		if (code == "" || issue.Code == code) && (needle == "" || strings.Contains(strings.ToLower(issue.Message), needle)) {
			lines = append(lines, issue.Line)
		}
	}
	sort.Ints(lines)
	return lines, nil
}

func referenceFindings(root, bin, path string, level int) (map[string][]int, error) {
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
	findings := map[string][]int{}
	for _, f := range report.Files {
		for _, m := range f.Messages {
			if m.Identifier == "phpstan.parse" {
				return nil, fmt.Errorf("PHPStan could not parse %s at line %d", path, m.Line)
			}
			findings[""] = append(findings[""], m.Line)
			if m.Identifier != "" {
				findings[m.Identifier] = append(findings[m.Identifier], m.Line)
			}
		}
	}
	for _, lines := range findings {
		sort.Ints(lines)
	}
	return findings, nil
}
