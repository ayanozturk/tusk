package analyse

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

type whitespaceFinding struct {
	Identifier string
	Line       int
}

type whitespaceFixture struct {
	Name     string
	Source   string
	Findings []whitespaceFinding
}

func readWhitespaceFixtures(t *testing.T) []whitespaceFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/phpstan-file-whitespace.json")
	if err != nil {
		t.Fatal(err)
	}
	var in []whitespaceFixture
	if err := json.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	if len(in) == 0 {
		t.Fatal("empty file whitespace proof")
	}
	return in
}

func sortWhitespaceFindings(out []whitespaceFinding) {
	slices.SortFunc(out, func(a, b whitespaceFinding) int {
		if d := cmp.Compare(a.Line, b.Line); d != 0 {
			return d
		}
		return cmp.Compare(a.Identifier, b.Identifier)
	})
}

func TestPHPStanFileWhitespaceRule(t *testing.T) {
	for _, f := range readWhitespaceFixtures(t) {
		t.Run(f.Name, func(t *testing.T) {
			source := []byte(f.Source)
			nodes, parsed := syntax.ParseCompactForAnalysis(source)
			if len(parsed.Diagnostics) > 0 || syntax.Print(parsed.File.Root) != f.Source {
				t.Fatalf("parse/identity failure: %v", parsed.Diagnostics)
			}
			sortWhitespaceFindings(f.Findings)
			for level := 0; level <= 10; level++ {
				ctx := &AnalysisContext{Content: source, Parsed: parsed, AnalysisLevel: &level}
				issues := RunAnalysisRulesWithContext(f.Name+".php", nodes, ctx)
				var got []whitespaceFinding
				for _, issue := range issues {
					if issue.Code != "Level0.FileWhitespace" {
						continue
					}
					var identifier string
					switch issue.Message {
					case "File begins with a UTF-8 BOM. Remove it to avoid sending bytes before headers.":
						identifier = "whitespace.bom"
					case "Trailing whitespace after PHP output. Remove the closing PHP tag or the whitespace.":
						identifier = "whitespace.fileEnd"
					default:
						t.Fatalf("unmapped file whitespace finding: %v", issue)
					}
					got = append(got, whitespaceFinding{Identifier: identifier, Line: issue.Line})
				}
				sortWhitespaceFindings(got)
				if !slices.Equal(got, f.Findings) {
					t.Fatalf("level %d: got %v, want %v", level, got, f.Findings)
				}
			}
		})
	}
}

func TestFileWhitespaceRequiresValidSource(t *testing.T) {
	if got := checkFileWhitespace("ast-only.php", nil, nil); len(got) != 0 {
		t.Fatalf("AST-only context gained a whitespace finding: %v", got)
	}
	source := []byte("<?php echo 1; ?>\n\n")
	parsed := syntax.Parse(source)
	if got := checkFileWhitespace("parsed.php", nil, &AnalysisContext{Parsed: parsed}); len(got) != 1 || got[0].Line != 2 {
		t.Fatalf("parsed-only source lost its finding: %v", got)
	}
	broken := []byte("<?php function f( { ?>\n\n")
	parsed = syntax.Parse(broken)
	if len(parsed.Diagnostics) == 0 {
		t.Fatal("bad test input: expected a parse diagnostic")
	}
	if got := checkFileWhitespace("malformed.php", nil, &AnalysisContext{Content: broken, Parsed: parsed}); len(got) != 0 {
		t.Fatalf("parse recovery must not emit an extra rule finding: %v", got)
	}
}

func TestPHPStanFileWhitespaceReference(t *testing.T) {
	binary := os.Getenv("TUSK_PHPSTAN_BIN")
	if binary == "" {
		t.Skip("set TUSK_PHPSTAN_BIN to the verified PHPStan 2.4.1 executable")
	}
	version, err := exec.Command(binary, "--version").Output()
	if err != nil || strings.TrimSpace(string(version)) != "PHPStan - PHP Static Analysis Tool 2.4.1" {
		t.Fatalf("expected PHPStan 2.4.1, got %q (%v)", version, err)
	}
	fixtures := t.TempDir()
	const profile = "parameters:\n  phpVersion: 80500\n  parallel:\n    maximumNumberOfProcesses: 1\n"
	config := filepath.Join(t.TempDir(), "phpstan.neon")
	if err := os.WriteFile(config, []byte(profile+"  tmpDir: "+filepath.Join(filepath.Dir(config), "cache")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	wants := map[string][]whitespaceFinding{}
	for _, f := range readWhitespaceFixtures(t) {
		name := f.Name + ".php"
		err := os.WriteFile(filepath.Join(fixtures, name), []byte(f.Source), 0600)
		if err != nil {
			t.Fatal(err)
		}
		sortWhitespaceFindings(f.Findings)
		wants[name] = f.Findings
	}
	for level := 0; level <= 10; level++ {
		out, err := exec.Command(binary, "analyse", "--no-progress", "--no-ansi",
			"--error-format=json", "--configuration="+config, fmt.Sprintf("--level=%d", level), fixtures).Output()
		var status *exec.ExitError
		if err != nil && (!errors.As(err, &status) || status.ExitCode() != 1) {
			t.Fatalf("level %d: PHPStan failed: %v: %s", level, err, out)
		}
		var report struct {
			Errors []string
			Files  map[string]struct{ Messages []whitespaceFinding }
		}
		if err := json.Unmarshal(out, &report); err != nil || len(report.Errors) != 0 {
			t.Fatalf("level %d: decode PHPStan report: %v, errors %v (%s)", level, err, report.Errors, out)
		}
		got := map[string][]whitespaceFinding{}
		for path, entry := range report.Files {
			for _, finding := range entry.Messages {
				switch finding.Identifier {
				case "phpstan.parse":
					t.Fatalf("level %d: reference failed to parse %s at %d", level, path, finding.Line)
				case "whitespace.bom", "whitespace.fileEnd":
					name := filepath.Base(path)
					got[name] = append(got[name], finding)
				}
			}
		}
		for name, findings := range got {
			if _, ok := wants[name]; !ok {
				t.Fatalf("level %d: unmapped file %s: %v", level, name, findings)
			}
		}
		for name, want := range wants {
			findings := got[name]
			sortWhitespaceFindings(findings)
			if !slices.Equal(findings, want) {
				t.Fatalf("level %d %s: reference got %v, want %v", level, name, findings, want)
			}
		}
	}
}

func BenchmarkPHPStanFileWhitespaceDiagnosticPath(b *testing.B) {
	for _, tc := range []struct {
		name   string
		source string
	}{
		{"NormalPHP", benchmarkFixtureSource},
		{"Template", "<?php namespace Example; ?>\n <main>\n<?php echo 1; ?>\n </main>\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			source := []byte(tc.source)
			nodes, parsed := syntax.ParseCompactForAnalysis(source)
			level := 0
			resolver := BuildProjectIndex(nil)
			for b.Loop() {
				ctx := &AnalysisContext{Content: source, Parsed: parsed, AnalysisLevel: &level, Resolver: resolver}
				RunAnalysisRulesWithContext("whitespace-bench.php", nodes, ctx)
			}
		})
	}
}
