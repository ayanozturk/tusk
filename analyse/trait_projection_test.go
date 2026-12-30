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

type traitProjectionFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Consumer string `json:"consumer"`
}

type traitProjectionFixture struct {
	Name     string                   `json:"name"`
	Files    map[string]string        `json:"files"`
	Findings []traitProjectionFinding `json:"findings"`
}

func readTraitProjectionFixtures(t *testing.T) []traitProjectionFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/phpstan-trait-projection.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []traitProjectionFixture
	if err := json.Unmarshal(data, &fixtures); err != nil || len(fixtures) == 0 {
		t.Fatalf("invalid trait projection fixtures: %v", err)
	}
	return fixtures
}

func sortTraitProjectionFindings(findings []traitProjectionFinding) {
	slices.SortFunc(findings, func(a, b traitProjectionFinding) int {
		if d := cmp.Compare(a.File, b.File); d != 0 {
			return d
		}
		if d := cmp.Compare(a.Line, b.Line); d != 0 {
			return d
		}
		return cmp.Compare(a.Consumer, b.Consumer)
	})
}

func sourceTraitProjection(t *testing.T, files map[string]string) []traitProjectionDecl {
	t.Helper()
	var decls []traitProjectionDecl
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	for _, name := range keys {
		parsed := syntax.Parse([]byte(files[name]))
		if len(parsed.Diagnostics) != 0 || syntax.Print(parsed.File.Root) != files[name] {
			t.Fatalf("%s: source parse/identity failed: %v", name, parsed.Diagnostics)
		}
		decls = append(decls, collectTraitProjectionDecls(name, parsed)...)
	}
	return decls
}

func TestTraitMethodProjectionAgainstStockFixtures(t *testing.T) {
	for _, fixture := range readTraitProjectionFixtures(t) {
		t.Run(fixture.Name, func(t *testing.T) {
			decls := sourceTraitProjection(t, fixture.Files)
			contexts, complete := projectTraitMethodContexts(decls, nil)
			if !complete {
				t.Fatalf("projection incomplete for known source: %#v", decls)
			}
			var got []traitProjectionFinding
			routes := make(map[string]bool)
			for _, context := range contexts {
				// Each reference fixture puts a declaration on the same
				// line as its originating concrete method. This tests
				// source ownership, consumer identity and multiplicity
				// without wiring the incomplete DeclareStrictTypesRule.
				if !context.Source.HasBody || context.Route == "" {
					t.Fatalf("lost concrete source method or route: %#v", context)
				}
				key := fmt.Sprintf("%s:%d:%s:%d:%s", context.Source.Declaration.File, context.Source.Declaration.Start.Offset, context.ConsumerSite.File, context.ConsumerSite.Start.Offset, context.Route)
				if routes[key] {
					t.Fatalf("duplicated method on same route: %#v", context)
				}
				routes[key] = true
				// Projection includes clean active methods too. The
				// reference discriminator is the explicit marker in
				// each triggering fixture's source method declaration.
				lines := strings.Split(fixture.Files[context.Source.Declaration.File], "\n")
				line := context.Source.Declaration.Start.Line
				if line < 1 || line > len(lines) {
					t.Fatalf("invalid projected method location: %#v", context)
				}
				if !strings.Contains(lines[line-1], "declare(strict_types=1)") {
					continue
				}
				got = append(got, traitProjectionFinding{File: context.Source.Declaration.File, Line: context.Source.Declaration.Start.Line, Consumer: context.Consumer})
			}
			sortTraitProjectionFindings(got)
			sortTraitProjectionFindings(fixture.Findings)
			if !slices.Equal(got, fixture.Findings) {
				t.Fatalf("got %#v, want %#v", got, fixture.Findings)
			}
			if fixture.Name == "outer-override" {
				if len(contexts) != 1 || contexts[0].Source.Owner != "Outer" || contexts[0].Source.Declaration.Start.Line != 3 {
					t.Fatalf("clean overriding method did not replace inner origin: %#v", contexts)
				}
			}
			if fixture.Name == "cross-file" {
				// Scanning dependencies resolves the graph, but both
				// origin and consumer must be analysed to emit a context.
				onlyTraits, ok := projectTraitMethodContexts(decls, map[string]bool{"trait.php": true})
				if !ok || len(onlyTraits) != 0 {
					t.Fatalf("indexed but unselected consumers emitted contexts: %#v", onlyTraits)
				}
				onlyConsumers, ok := projectTraitMethodContexts(decls, map[string]bool{"classes.php": true})
				if !ok || len(onlyConsumers) != 0 {
					t.Fatalf("scanned but unselected trait source emitted contexts: %#v", onlyConsumers)
				}
				both, ok := projectTraitMethodContexts(decls, map[string]bool{"trait.php": true, "classes.php": true})
				if !ok || !slices.Equal(both, contexts) {
					t.Fatalf("co-selected source and consumers lost origins: %#v", both)
				}
			}
		})
	}
}

func TestTraitProjectionUnresolvedGraphsAreConservative(t *testing.T) {
	for name, source := range map[string]string{
		"cycle":     "<?php trait A { use B; } trait B { use A; } class C { use A; }",
		"unknown":   "<?php class C { use NotIndexed; }",
		"conflict":  "<?php trait A { function f() {} } trait B { function f() {} } class C { use A, B; }",
		"duplicate": "<?php trait A { function f() {} } trait A { function g() {} } class C { use A; }",
	} {
		t.Run(name, func(t *testing.T) {
			decls := sourceTraitProjection(t, map[string]string{"input.php": source})
			contexts, complete := projectTraitMethodContexts(decls, nil)
			if complete || len(contexts) != 0 {
				t.Fatalf("unresolved graph reported exhaustive contexts: complete=%v, contexts=%#v", complete, contexts)
			}
		})
	}
}

type traitProjectionReferenceReport struct {
	Errors []string                                `json:"errors"`
	Files  map[string]traitProjectionReferenceFile `json:"files"`
}
type traitProjectionReferenceFile struct {
	Messages []traitProjectionReferenceMessage `json:"messages"`
}
type traitProjectionReferenceMessage struct {
	Line       int    `json:"line"`
	Identifier string `json:"identifier"`
	Message    string `json:"message"`
}

func traitProjectionReferenceBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("TUSK_PHPSTAN_BIN")
	if binary == "" {
		t.Skip("set TUSK_PHPSTAN_BIN to the verified PHPStan 2.4.1 executable")
	}
	version, err := exec.Command(binary, "--version").Output()
	if err != nil || strings.TrimSpace(string(version)) != "PHPStan - PHP Static Analysis Tool 2.4.1" {
		t.Fatalf("expected PHPStan 2.4.1, got %q (%v)", version, err)
	}
	return binary
}

func runTraitProjectionReference(t *testing.T, binary, config string, paths []string, level int) []traitProjectionFinding {
	t.Helper()
	return runTraitProjectionReferenceRule(t, binary, config, paths, level, "declareStrictTypes.notFirst", "")
}

func runTraitProjectionReferenceRule(t *testing.T, binary, config string, paths []string, level int, identifier, wantMessage string) []traitProjectionFinding {
	t.Helper()
	args := []string{"analyse", "--no-progress", "--no-ansi", "--error-format=json", "--configuration=" + config, fmt.Sprintf("--level=%d", level)}
	out, err := exec.Command(binary, append(args, paths...)...).Output()
	var status *exec.ExitError
	if err != nil && (!errors.As(err, &status) || status.ExitCode() != 1) {
		t.Fatalf("level %d PHPStan failed: %v: %s", level, err, out)
	}
	var report traitProjectionReferenceReport
	if err := json.Unmarshal(out, &report); err != nil || len(report.Errors) != 0 {
		t.Fatalf("level %d invalid reference report: %v %v: %s", level, err, report.Errors, out)
	}
	var got []traitProjectionFinding
	for path, entry := range report.Files {
		got = appendTraitProjectionReferenceFile(t, got, path, entry, identifier, wantMessage)
	}
	sortTraitProjectionFindings(got)
	return got
}

func appendTraitProjectionReferenceFile(t *testing.T, got []traitProjectionFinding, path string, entry traitProjectionReferenceFile, identifier, wantMessage string) []traitProjectionFinding {
	t.Helper()
	physical, context, present := strings.Cut(path, " (in context of ")
	for _, message := range entry.Messages {
		if message.Identifier == "phpstan.parse" {
			t.Fatalf("reference parse failure %s:%d", path, message.Line)
		}
		if message.Identifier != identifier {
			continue
		}
		if wantMessage != "" && message.Message != wantMessage {
			t.Fatalf("%s:%d: message %q, want %q", path, message.Line, message.Message, wantMessage)
		}
		if !present {
			t.Fatalf("missing reference consumer context: %s", path)
		}
		got = append(got, traitProjectionFinding{File: filepath.Base(physical), Line: message.Line, Consumer: normalizeTraitReferenceConsumer(context)})
	}
	return got
}

func normalizeTraitReferenceConsumer(context string) string {
	context = strings.TrimSuffix(context, ")")
	if strings.HasPrefix(context, "class@anonymous/") {
		return "class@anonymous/" + filepath.Base(strings.TrimPrefix(context, "class@anonymous/"))
	}
	return strings.TrimPrefix(context, "class ")
}

const traitProjectionReferenceProfile = "parameters:\n  phpVersion: 80500\n  parallel:\n    maximumNumberOfProcesses: 1\n"

func TestPHPStanTraitProjectionReference(t *testing.T) {
	binary := traitProjectionReferenceBinary(t)
	for _, fixture := range readTraitProjectionFixtures(t) {
		t.Run(fixture.Name, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "phpstan.neon")
			if err := os.WriteFile(config, []byte(traitProjectionReferenceProfile+"  tmpDir: "+filepath.Join(dir, "cache")+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var paths []string
			for name, source := range fixture.Files {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(source), 0600); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, path)
			}
			slices.Sort(paths)
			sortTraitProjectionFindings(fixture.Findings)
			for _, level := range []int{0, 10} {
				got := runTraitProjectionReference(t, binary, config, paths, level)
				if !slices.Equal(got, fixture.Findings) {
					t.Fatalf("level %d reference got %#v, want %#v", level, got, fixture.Findings)
				}
			}
		})
	}
}

func TestPHPStanTraitProjectionSelectedFilesReference(t *testing.T) {
	binary := traitProjectionReferenceBinary(t)
	var fixture traitProjectionFixture
	for _, f := range readTraitProjectionFixtures(t) {
		if f.Name == "cross-file" {
			fixture = f
			break
		}
	}
	if len(fixture.Files) != 2 || len(fixture.Findings) != 2 {
		t.Fatal("missing cross-file selection oracle fixture")
	}
	decls := sourceTraitProjection(t, fixture.Files)
	dir := t.TempDir()
	for name, source := range fixture.Files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name     string
		analysed []string
		scanned  []string
		want     []traitProjectionFinding
	}{
		{"trait-only", []string{"trait.php"}, []string{"classes.php"}, nil},
		{"consumer-only", []string{"classes.php"}, []string{"trait.php"}, nil},
		{"both", []string{"trait.php", "classes.php"}, nil, fixture.Findings},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			selected := make(map[string]bool)
			var paths []string
			for _, f := range tc.analysed {
				selected[f] = true
				paths = append(paths, filepath.Join(dir, f))
			}
			slices.Sort(paths)
			contexts, complete := projectTraitMethodContexts(decls, selected)
			if !complete {
				t.Fatalf("scanned dependency graph lost completeness: %#v", contexts)
			}
			var projected []traitProjectionFinding
			for _, context := range contexts {
				projected = append(projected, traitProjectionFinding{File: context.Source.Declaration.File, Line: context.Source.Declaration.Start.Line, Consumer: context.Consumer})
			}
			sortTraitProjectionFindings(projected)
			sortTraitProjectionFindings(tc.want)
			if !slices.Equal(projected, tc.want) {
				t.Fatalf("selection projection got %#v, want %#v", projected, tc.want)
			}
			config := filepath.Join(dir, tc.name+".neon")
			profile := traitProjectionReferenceProfile + fmt.Sprintf("  tmpDir: %q\n", filepath.Join(dir, "cache-"+tc.name))
			if len(tc.scanned) > 0 {
				profile += "  scanFiles:\n"
				for _, name := range tc.scanned {
					profile += fmt.Sprintf("    - %q\n", filepath.Join(dir, name))
				}
			}
			if err := os.WriteFile(config, []byte(profile), 0600); err != nil {
				t.Fatal(err)
			}
			for _, level := range []int{0, 10} {
				got := runTraitProjectionReference(t, binary, config, paths, level)
				if !slices.Equal(got, tc.want) {
					t.Fatalf("level %d selected-file reference got %#v, want %#v", level, got, tc.want)
				}
			}
		})
	}
}

func sparseTraitProjectionSource() []byte {
	var source strings.Builder
	source.WriteString("<?php trait T { function f() {} }\n")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&source, "class Unrelated%d { function f() {} }\n", i)
	}
	source.WriteString("class Consumer { use T; }\n")
	return []byte(source.String())
}

func TestTraitProjectionSparseMetadata(t *testing.T) {
	decls := sourceTraitProjection(t, map[string]string{"sparse.php": string(sparseTraitProjectionSource())})
	if len(decls) != 2 || decls[0].Name != "T" || decls[1].Name != "Consumer" {
		t.Fatalf("collected unrelated class metadata: %d declarations", len(decls))
	}
	contexts, complete := projectTraitMethodContexts(decls, nil)
	if !complete || len(contexts) != 1 || contexts[0].Consumer != "Consumer" {
		t.Fatalf("sparse source lost active consumer: %#v", contexts)
	}
}

func TestTraitProjectionRouteStable(t *testing.T) {
	for _, file := range []string{"short.php", strings.Repeat("long/", 30) + "trait.php"} {
		for _, offset := range []int{0, 123, 987654321} {
			loc := SourceLocation{File: file}
			loc.Start.Offset = offset
			for _, ordinal := range []int{0, 17, 1234} {
				want := fmt.Sprintf("%s:%d/%d>", file, offset, ordinal)
				if got := traitProjectionRoute(loc, ordinal); got != want {
					t.Fatalf("route got %q, want %q", got, want)
				}
			}
		}
	}
}

func BenchmarkTraitProjection(b *testing.B) {
	b.Run("no-trait-source", func(b *testing.B) {
		var source strings.Builder
		source.WriteString("<?php\n")
		for i := 0; i < 2000; i++ {
			fmt.Fprintf(&source, "class C%d { function f() {} }\n", i)
		}
		parsed := syntax.Parse([]byte(source.String()))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = collectTraitProjectionDecls("no-trait.php", parsed)
		}
	})
	b.Run("sparse-source-2000", func(b *testing.B) {
		parsed := syntax.Parse(sparseTraitProjectionSource())
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if decls := collectTraitProjectionDecls("sparse.php", parsed); len(decls) != 2 {
				b.Fatal(len(decls))
			}
		}
	})
	b.Run("fanout-2000", func(b *testing.B) {
		var source strings.Builder
		source.WriteString("<?php trait T { function f() {} }\n")
		for i := 0; i < 2000; i++ {
			fmt.Fprintf(&source, "class C%d { use T; }\n", i)
		}
		parsed := syntax.Parse([]byte(source.String()))
		decls := collectTraitProjectionDecls("fanout.php", parsed)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			contexts, complete := projectTraitMethodContexts(decls, nil)
			if !complete || len(contexts) != 2000 {
				b.Fatal(len(contexts), complete)
			}
		}
	})
}
