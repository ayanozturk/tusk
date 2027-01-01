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

type declarationFinding struct {
	Line    int
	Message string
}

type declarationCase struct {
	name string
	want []declarationFinding
}

func declarationFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "phpstan-rules", "audit", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var source string
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	return source
}

func equalDeclarationFindings(t *testing.T, level int, got, want []declarationFinding) {
	t.Helper()
	cmpFinding := func(a, b declarationFinding) int {
		if d := cmp.Compare(a.Line, b.Line); d != 0 {
			return d
		}
		return cmp.Compare(a.Message, b.Message)
	}
	slices.SortFunc(got, cmpFinding)
	want = slices.Clone(want)
	slices.SortFunc(want, cmpFinding)
	if !slices.Equal(got, want) {
		t.Fatalf("level %d: got %+v; want %+v", level, got, want)
	}
}

func testDeclarationEngine(t *testing.T, cases []declarationCase, match func(AnalysisIssue) bool) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testDeclarationEngineCase(t, tc, match)
		})
	}
}

func testDeclarationEngineCase(t *testing.T, tc declarationCase, match func(AnalysisIssue) bool) {
	t.Helper()
	source := declarationFixture(t, tc.name)
	nodes, parsed := syntax.ParseCompactForAnalysis([]byte(source))
	if len(parsed.Diagnostics) != 0 || syntax.Print(parsed.File.Root) != source {
		t.Fatalf("parse or lossless identity failed: %v", parsed.Diagnostics)
	}
	filename := tc.name + ".php"
	for level := 0; level <= 10; level++ {
		ctx := &AnalysisContext{Content: []byte(source), Parsed: parsed, AnalysisLevel: &level}
		issues := RunAnalysisRulesWithContext(filename, nodes, ctx)
		got := declarationEngineFindings(t, filename, issues, match)
		equalDeclarationFindings(t, level, got, tc.want)
	}
}

func declarationEngineFindings(t *testing.T, filename string, issues []AnalysisIssue, match func(AnalysisIssue) bool) []declarationFinding {
	t.Helper()
	var got []declarationFinding
	for _, issue := range issues {
		if !match(issue) {
			continue
		}
		if issue.Filename != filename || issue.Column < 1 || issue.EndLine < issue.Line {
			t.Errorf("bad physical diagnostic span: %+v", issue)
		}
		got = append(got, declarationFinding{Line: issue.Line, Message: issue.Message})
	}
	return got
}

// The external oracle remains opt-in for local Go runs and uses the stock
// pinned registry with only the audited identifier selected from its output.
func testDeclarationReference(t *testing.T, identifier string, cases []declarationCase) {
	t.Helper()
	binary := declarationReferenceBinary(t)
	config, paths := prepareDeclarationReference(t, cases)
	for level := 0; level <= 10; level++ {
		report := runDeclarationReference(t, binary, config, paths, level)
		for i, tc := range cases {
			got := declarationReferenceFindings(t, report, paths[i], identifier, level, tc.name)
			equalDeclarationFindings(t, level, got, tc.want)
		}
	}
}

func declarationReferenceBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("TUSK_PHPSTAN_BIN")
	if binary == "" {
		t.Skip("set TUSK_PHPSTAN_BIN to the pinned reference executable")
	}
	version, err := exec.Command(binary, "--version").Output()
	if err != nil || strings.TrimSpace(string(version)) != "PHPStan - PHP Static Analysis Tool 2.4.1" {
		t.Fatalf("unexpected reference version %q: %v", version, err)
	}
	return binary
}

func prepareDeclarationReference(t *testing.T, cases []declarationCase) (string, []string) {
	t.Helper()
	root := t.TempDir()
	config := filepath.Join(root, "reference.neon")
	if err := os.WriteFile(config, []byte("parameters:\n  phpVersion: 80500\n  tmpDir: "+filepath.Join(root, "cache")+"\n  parallel:\n    maximumNumberOfProcesses: 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(cases))
	for _, tc := range cases {
		path := filepath.Join(root, tc.name+".php")
		if err := os.WriteFile(path, []byte(declarationFixture(t, tc.name)), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return config, paths
}

type declarationReferenceReport struct {
	Errors []string
	Files  map[string]struct {
		Messages []struct {
			Identifier string
			declarationFinding
		}
	}
}

func runDeclarationReference(t *testing.T, binary, config string, paths []string, level int) declarationReferenceReport {
	t.Helper()
	args := append([]string{"analyse", "--no-progress", "--no-ansi", "--error-format=json", "--configuration=" + config, fmt.Sprintf("--level=%d", level)}, paths...)
	out, err := exec.Command(binary, args...).Output()
	var status *exec.ExitError
	if err != nil && (!errors.As(err, &status) || status.ExitCode() != 1) {
		t.Fatalf("level %d: reference failed: %v: %s", level, err, out)
	}
	var report declarationReferenceReport
	if err := json.Unmarshal(out, &report); err != nil || len(report.Errors) != 0 {
		t.Fatalf("level %d: invalid reference report: %v, %v", level, err, report.Errors)
	}
	return report
}

func declarationReferenceFindings(t *testing.T, report declarationReferenceReport, path, identifier string, level int, name string) []declarationFinding {
	t.Helper()
	var got []declarationFinding
	for file, group := range report.Files {
		// The JSON formatter qualifies a physical trait file by each
		// consuming class. Match the physical file without deduplicating.
		if !isDeclarationReferenceFile(file, path) {
			continue
		}
		for _, finding := range group.Messages {
			if finding.Identifier == "phpstan.parse" {
				t.Fatalf("level %d %s: reference parse issue %+v", level, name, finding)
			}
			if finding.Identifier == identifier {
				got = append(got, finding.declarationFinding)
			}
		}
	}
	return got
}

func isDeclarationReferenceFile(file, path string) bool {
	return file == path || (strings.HasPrefix(file, path+" (in context of class ") && strings.HasSuffix(file, ")"))
}

var interfaceMethodVisibilityCases = []declarationCase{
	{"interface-method-visibility", []declarationFinding{
		{6, "Method Contracts\\Reader::hide() cannot use non-public visibility in interface."},
		{7, "Method Contracts\\Reader::MixedCase() cannot use non-public visibility in interface."},
		{8, "Method Contracts\\Reader::tagged() cannot use non-public visibility in interface."},
		{13, "Method Contracts\\Reader::manyTags() cannot use non-public visibility in interface."},
		{18, "Method Contracts\\Child::notPublic() cannot use non-public visibility in interface."},
		{22, "Method GlobalContract::local() cannot use non-public visibility in interface."},
	}},
	{"interface-method-visibility-clean", nil},
	{"interface-method-visibility-nested", []declarationFinding{
		{4, "Method Contracts\\Duplicates::clash() cannot use non-public visibility in interface."},
		{7, "Method Contracts\\Duplicates::SECOND() cannot use non-public visibility in interface."},
		{8, "Method Contracts\\Duplicates::éclair() cannot use non-public visibility in interface."},
		{12, "Method Contracts\\InsideFunction::test() cannot use non-public visibility in interface."},
		{16, "Method Contracts\\AfterReturn::marker() cannot use non-public visibility in interface."},
		{19, "Method Contracts\\FalseBranch::hidden() cannot use non-public visibility in interface."},
		{23, "Method Contracts\\SwitchBranch::hidden() cannot use non-public visibility in interface."},
	}},
	{"interface-method-visibility-nested-clean", nil},
}

func TestInterfaceMethodVisibilityRule(t *testing.T) {
	testDeclarationEngine(t, interfaceMethodVisibilityCases, func(i AnalysisIssue) bool {
		return i.Code == level0ClassModelCode && strings.HasSuffix(i.Message, "() cannot use non-public visibility in interface.")
	})
}

func TestInterfaceMethodVisibilityStandalone(t *testing.T) {
	for _, tc := range interfaceMethodVisibilityCases {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(declarationFixture(t, tc.name))
			ctx := &AnalysisContext{Resolver: BuildProjectIndex(nil), Content: source}
			filename := tc.name + ".php"
			got := declarationEngineFindings(t, filename, CheckClassModelIssuesFromCST(filename, source, ctx), func(i AnalysisIssue) bool {
				return i.Code == level0ClassModelCode && strings.HasSuffix(i.Message, "() cannot use non-public visibility in interface.")
			})
			equalDeclarationFindings(t, 0, got, tc.want)
		})
	}
}

func TestInterfaceMethodVisibilityReference(t *testing.T) {
	testDeclarationReference(t, "method.visibility", interfaceMethodVisibilityCases)
}

func BenchmarkInterfaceClassModelPublicDeclarations(b *testing.B) {
	var fixture strings.Builder
	fixture.WriteString("<?php interface Contract {")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&fixture, "public function write%d(int|string $value): void;\n", i)
	}
	fixture.WriteByte('}')
	source := []byte(fixture.String())
	parsed := syntax.Parse(source)
	var node *syntax.RedNode
	parsed.File.Root.ForEachChildDesc(func(g *syntax.GreenNode, offset int) bool {
		if g.Kind() == syntax.KindInterfaceDecl {
			node = &syntax.RedNode{File: parsed.File, Green: g, Offset: offset}
			return false
		}
		return true
	})
	if node == nil || len(parsed.Diagnostics) > 0 {
		b.Fatalf("fixture invalid: %v", parsed.Diagnostics)
	}
	ctx := &AnalysisContext{Resolver: BuildProjectIndex(nil)}
	b.Run("Lower", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			decl := syntax.LowerInterfaceDeclNode(node, parsed.File)
			appendClassModelOnNode("bench.php", decl, FileTypeContext{}, ctx, &issues)
		}
		if len(issues) > 0 {
			b.Fatal(issues)
		}
	})
	b.Run("CST", func(b *testing.B) {
		b.ReportAllocs()
		var issues []AnalysisIssue
		for b.Loop() {
			appendInterfaceClassModelFromCST("bench.php", node, FileTypeContext{}, ctx, &issues, true)
		}
		if len(issues) > 0 {
			b.Fatal(issues)
		}
	})
}
