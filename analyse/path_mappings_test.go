package analyse

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ayanozturk/tusk/ast"
)

func TestResolveIncludePathWithMappings(t *testing.T) {
	mappings := map[string]string{
		"/rg_core":        "/Volumes/RG-DOCK/rg_core",
		"/rg_core/vendor": "/Volumes/RG-DOCK/shared-vendor",
		"/trailing/":      "/local/trailing/",
	}

	cases := []struct {
		name     string
		filename string
		include  string
		want     string
	}{
		{
			name:     "container_prefix",
			filename: "/Volumes/RG-DOCK/rg_core/tests/Test.php",
			include:  "/rg_core/app/app.php",
			want:     filepath.Join("/Volumes/RG-DOCK/rg_core", "app", "app.php"),
		},
		{
			name:     "longest_prefix_wins",
			filename: "/Volumes/RG-DOCK/rg_core/tests/Test.php",
			include:  "/rg_core/vendor/autoload.php",
			want:     filepath.Join("/Volumes/RG-DOCK/shared-vendor", "autoload.php"),
		},
		{
			name:     "segment_boundary_enforced",
			filename: "/Volumes/RG-DOCK/rg_core/tests/Test.php",
			include:  "/rg_core_other/app.php",
			want:     "/rg_core_other/app.php",
		},
		{
			name:     "trailing_slash_normalized",
			filename: "/local/trailing/a.php",
			include:  "/trailing/sub/file.php",
			want:     filepath.Join("/local/trailing", "sub", "file.php"),
		},
		{
			name:     "relative_include_unchanged",
			filename: "/local/dir/Test.php",
			include:  "helper.php",
			want:     filepath.Join("/local/dir", "helper.php"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveIncludePathWithMappings(tc.filename, tc.include, mappings)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLevel0RequireUsesPathMappings(t *testing.T) {
	localRoot := t.TempDir()
	appFile := filepath.Join(localRoot, "app", "app.php")
	if err := os.MkdirAll(filepath.Dir(appFile), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(appFile, []byte("<?php\nreturn [];\n"), 0644); err != nil {
		t.Fatalf("write app.php: %v", err)
	}

	testFile := filepath.Join(localRoot, "tests", "DeprovisionConsumerTest.php")
	src := "<?php\n$a = require '/rg_core/app/app.php';\n$b = require '/rg_core/app/missing.php';\n"
	nodes := parsePHPForLevel0(t, src)
	project := BuildProjectIndex(map[string][]ast.Node{testFile: nodes})
	level := 0

	// Without pathMappings, both container paths are flagged.
	unmapped := RunAnalysisRulesWithContext(testFile, nodes, &AnalysisContext{
		Resolver:      project,
		AnalysisLevel: &level,
		Content:       []byte(src),
	})
	if !hasIssueContaining(unmapped, level0LanguageCode, `"/rg_core/app/app.php"`) {
		t.Fatalf("expected unmapped require to report missing file, got %#v", unmapped)
	}

	// With pathMappings, the existing mapped file passes while the missing one still reports.
	mapped := RunAnalysisRulesWithContext(testFile, nodes, &AnalysisContext{
		Resolver:      project,
		AnalysisLevel: &level,
		Content:       []byte(src),
		PathMappings:  map[string]string{"/rg_core": localRoot},
	})
	if hasIssueContaining(mapped, level0LanguageCode, `"/rg_core/app/app.php"`) {
		t.Fatalf("expected mapped existing file not to report, got %#v", mapped)
	}
	if !hasIssueContaining(mapped, level0LanguageCode, `"/rg_core/app/missing.php"`) {
		t.Fatalf("expected mapped missing file to still report, got %#v", mapped)
	}
}
