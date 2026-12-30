package analyse

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func traitAttributeProjectionFixtures(t *testing.T) []traitProjectionFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/phpstan-trait-attribute-projection.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []traitProjectionFixture
	if err := json.Unmarshal(data, &fixtures); err != nil || len(fixtures) != 4 {
		t.Fatalf("invalid trait attribute projection fixtures: %v", err)
	}
	return fixtures
}

func attributeProjectionSources(t *testing.T, files map[string]string) []traitAttributeProjectionSource {
	t.Helper()
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	sources := make([]traitAttributeProjectionSource, 0, len(files))
	for _, name := range keys {
		src := files[name]
		res := syntax.Parse([]byte(src))
		if len(res.Diagnostics) != 0 || syntax.Print(res.File.Root) != src {
			t.Fatalf("%s: source parse/identity failed: %v", name, res.Diagnostics)
		}
		var ordinary []AnalysisIssue
		appendTraitAttributeIssues(name, res, &ordinary)
		if len(ordinary) != 0 {
			t.Fatalf("%s: top-level checking duplicated a method-owned finding: %#v", name, ordinary)
		}
		sources = append(sources, collectTraitAttributeProjectionSource(name, res))
	}
	return sources
}

func attributeProjectionFindings(t *testing.T, projected []projectedTraitAttributeIssue, files map[string]string) []traitProjectionFinding {
	t.Helper()
	var got []traitProjectionFinding
	seen := make(map[string]bool)
	for _, d := range projected {
		issue := d.Issue
		rows := strings.Split(files[issue.Filename], "\n")
		if issue.Line < 1 || issue.Line > len(rows) || issue.Column < 1 || issue.Column > len(rows[issue.Line-1]) ||
			!strings.HasPrefix(rows[issue.Line-1][issue.Column-1:], "#[") || issue.EndLine < issue.Line ||
			issue.Code != level0LanguageCode || issue.Message != traitAttributeMessage ||
			d.Route == "" || d.ConsumerSite.File == "" {
			t.Fatalf("invalid source location or context: %#v", d)
		}
		key := fmt.Sprintf("%s:%d:%d:%s:%d:%s", issue.Filename, issue.Line, issue.Column, d.ConsumerSite.File, d.ConsumerSite.Start.Offset, d.Route)
		if seen[key] {
			t.Fatalf("same physical site on same route duplicated: %#v", d)
		}
		seen[key] = true
		got = append(got, traitProjectionFinding{File: issue.Filename, Line: issue.Line, Consumer: d.Consumer})
	}
	sortTraitProjectionFindings(got)
	return got
}

func TestTraitAttributeMethodSiteProjection(t *testing.T) {
	for _, fixture := range traitAttributeProjectionFixtures(t) {
		t.Run(fixture.Name, func(t *testing.T) { assertTraitAttributeProjectionFixture(t, fixture) })
	}
}

func assertTraitAttributeProjectionFixture(t *testing.T, fixture traitProjectionFixture) {
	t.Helper()
	sources := attributeProjectionSources(t, fixture.Files)
	projected, complete := projectTraitAttributeSites(sources, nil)
	got := attributeProjectionFindings(t, projected, fixture.Files)
	sortTraitProjectionFindings(fixture.Findings)
	if !complete || !slices.Equal(got, fixture.Findings) {
		t.Fatalf("complete=%v: got %#v, want %#v", complete, got, fixture.Findings)
	}
	if fixture.Name == "cross-file" {
		assertTraitAttributeCoSelection(t, sources, projected)
	}
}

func assertTraitAttributeCoSelection(t *testing.T, sources []traitAttributeProjectionSource, projected []projectedTraitAttributeIssue) {
	t.Helper()
	for _, selection := range []map[string]bool{{}, {"trait.php": true}, {"classes.php": true}} {
		if got, ok := projectTraitAttributeSites(sources, selection); !ok || len(got) != 0 {
			t.Fatalf("unselected source or consumer produced findings: %#v, %v", got, ok)
		}
	}
	both := map[string]bool{"trait.php": true, "classes.php": true}
	if got, ok := projectTraitAttributeSites(sources, both); !ok || !slices.Equal(got, projected) {
		t.Fatalf("explicit co-selection differs: %#v, %v", got, ok)
	}
}

func TestTraitAttributeMethodSiteNoCandidateSkipsGraph(t *testing.T) {
	t.Run("unknown graph not needed", assertTraitAttributeCandidateFreeGraph)
	t.Run("duplicate source record is incomplete", assertTraitAttributeDuplicateSource)
	t.Run("ordinary and unused trait distinct", assertTraitAttributeUnusedTrait)
}

func assertTraitAttributeCandidateFreeGraph(t *testing.T) {
	t.Helper()
	files := map[string]string{"no-candidate.php": "<?php class A { use Unknown; }"}
	sources := attributeProjectionSources(t, files)
	if len(sources[0].declarations) != 1 || len(sources[0].sites) != 0 {
		t.Fatalf("expected a graph edge, not a diagnostic site: %#v", sources)
	}
	if got, complete := projectTraitAttributeSites(sources, nil); got != nil || !complete {
		t.Fatalf("candidate-free projection should bypass the graph: %#v %v", got, complete)
	}
	if n := testing.AllocsPerRun(20, func() { _, _ = projectTraitAttributeSites(sources, nil) }); n != 0 {
		t.Fatalf("candidate-free projection allocated %.1f objects", n)
	}
}

func assertTraitAttributeDuplicateSource(t *testing.T) {
	t.Helper()
	files := map[string]string{"trait.php": "<?php trait Outer { function f() { #[Attribute] trait Inner {} } } class C { use Outer; }"}
	sources := attributeProjectionSources(t, files)
	if len(sources[0].sites) != 1 {
		t.Fatal("expected one source-method site")
	}
	sources = append(sources, sources[0])
	if got, complete := projectTraitAttributeSites(sources, nil); len(got) != 0 || complete {
		t.Fatalf("duplicate producer must not invent duplicate routes: %#v %v", got, complete)
	}
}

func assertTraitAttributeUnusedTrait(t *testing.T) {
	t.Helper()
	src := []byte("<?php\n#[Attribute]\ntrait Direct {}\ntrait Unused { function f() { #[Attribute] trait Inner {} } }")
	res := syntax.Parse(src)
	if len(res.Diagnostics) != 0 {
		t.Fatal(res.Diagnostics)
	}
	var ordinary []AnalysisIssue
	appendTraitAttributeIssues("direct.php", res, &ordinary)
	if len(ordinary) != 1 || ordinary[0].Line != 2 {
		t.Fatalf("unexpected ordinary findings: %#v", ordinary)
	}
	source := collectTraitAttributeProjectionSource("direct.php", res)
	if len(source.sites) != 1 {
		t.Fatalf("expected one dormant method site: %#v", source.sites)
	}
	if got, ok := projectTraitAttributeSites([]traitAttributeProjectionSource{source}, nil); len(got) != 0 || !ok {
		t.Fatalf("unused trait emitted method sites: %#v, %v", got, ok)
	}
}

func TestPHPStanTraitAttributeMethodSiteReference(t *testing.T) {
	bin := traitProjectionReferenceBinary(t)
	for _, f := range traitAttributeProjectionFixtures(t) {
		t.Run(f.Name, func(t *testing.T) {
			dir := t.TempDir()
			var paths []string
			for name, text := range f.Files {
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, p)
			}
			slices.Sort(paths)
			sources := attributeProjectionSources(t, f.Files)
			projected, ok := projectTraitAttributeSites(sources, nil)
			got := attributeProjectionFindings(t, projected, f.Files)
			sortTraitProjectionFindings(f.Findings)
			if !ok || !slices.Equal(got, f.Findings) {
				t.Fatalf("candidate got %#v, want %#v", got, f.Findings)
			}
			for _, level := range []int{0, 10} {
				config := filepath.Join(dir, "phpstan.neon")
				profile := traitProjectionReferenceProfile + fmt.Sprintf("  tmpDir: %q\n", filepath.Join(dir, fmt.Sprintf("cache-%d", level)))
				if err := os.WriteFile(config, []byte(profile), 0600); err != nil {
					t.Fatal(err)
				}
				want := runTraitProjectionReferenceRule(t, bin, config, paths, level, "attribute.trait", traitAttributeMessage)
				if !slices.Equal(got, want) {
					t.Fatalf("level %d candidate got %#v, PHPStan wants %#v", level, got, want)
				}
			}
		})
	}
}

// The linear version is a correctness-equivalent benchmark control, not a
// runtime path. It compares each active route with every candidate site.
func linearTraitAttributeSiteJoin(source traitAttributeProjectionSource) []projectedTraitAttributeIssue {
	contexts, _ := projectTraitMethodContexts(source.declarations, nil)
	var out []projectedTraitAttributeIssue
	for _, context := range contexts {
		key := traitAttributeContextKey(context)
		for _, site := range source.sites {
			if site.key() == key {
				out = append(out, attributeIssueInContext(site.issue, context))
			}
		}
	}
	return out
}

func BenchmarkTraitAttributeSiteProjection(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\ntrait Source {\n")
	for i := range 96 {
		fmt.Fprintf(&src, "function f%d() { #[Attribute] trait Inner%d {} }\n", i, i)
	}
	src.WriteString("}\n")
	for i := range 80 {
		fmt.Fprintf(&src, "class C%d { use Source; }\n", i)
	}
	res := syntax.Parse([]byte(src.String()))
	if len(res.Diagnostics) != 0 {
		b.Fatal(res.Diagnostics)
	}
	source := collectTraitAttributeProjectionSource("fanout.php", res)
	sources := []traitAttributeProjectionSource{source}
	got, ok := projectTraitAttributeSites(sources, nil)
	want := linearTraitAttributeSiteJoin(source)
	if !ok || len(got) != 96*80 || !slices.Equal(got, want) {
		b.Fatalf("benchmark inputs differ: complete=%v, indexed=%d, linear=%d", ok, len(got), len(want))
	}
	b.Run("indexed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = projectTraitAttributeSites(sources, nil)
		}
	})
	b.Run("linear-control", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = linearTraitAttributeSiteJoin(source)
		}
	})
	b.Run("no-site", func(b *testing.B) {
		b.ReportAllocs()
		source.sites = nil
		empty := []traitAttributeProjectionSource{source}
		for b.Loop() {
			_, _ = projectTraitAttributeSites(empty, nil)
		}
	})
}
