package analyse

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

func TestPHPStanDeclareStrictTypesDirectFileSubset(t *testing.T) {
	cases := []struct {
		name, source string
		want         []string
	}{
		{"valid", "<?php\ndeclare(strict_types=1);\n", nil},
		{"zero", "<?php\ndeclare(strict_types=0);\n", nil},
		{"hex", "<?php\ndeclare(strict_types=0x1);\n", nil},
		{"leading-zero", "<?php\ndeclare(strict_types=01);\n", nil},
		{"invalid-int", "<?php\ndeclare(strict_types=2);\n", []string{"2:declareStrictTypes.value"}},
		{"invalid-float", "<?php\ndeclare(strict_types=1.0);\n", []string{"2:declareStrictTypes.value"}},
		{"invalid-string", "<?php\ndeclare(strict_types=\"1\");\n", []string{"2:declareStrictTypes.value"}},
		{"invalid-boolean", "<?php\ndeclare(strict_types=true);\n", []string{"2:declareStrictTypes.value"}},
		{"invalid-negative", "<?php\ndeclare(strict_types=-1);\n", []string{"2:declareStrictTypes.value"}},
		{"after-ticks", "<?php\ndeclare(ticks=1);\ndeclare(strict_types=1);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"after-stmt", "<?php\necho 1;\ndeclare(strict_types=1);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"after-empty", "<?php\n;\ndeclare(strict_types=1);\n", nil},
		{"after-comment-empty", "<?php\n/* hi */;\ndeclare(strict_types=1);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"comment", "<?php\n/* hi */\ndeclare(strict_types=1);\n", nil},
		{"namespace", "<?php\nnamespace Example;\ndeclare(strict_types=1);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"after-html", "html\n<?php\ndeclare(strict_types=1);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"shebang", "#!/usr/bin/env php\n<?php\ndeclare(strict_types=1);\n", nil},
		{"duplicate", "<?php\ndeclare(strict_types=1, strict_types=2);\n", nil},
		{"ticks", "<?php\ndeclare(ticks=1, strict_types=1);\n", nil},
		{"uppercase", "<?php\ndeclare(STRICT_TYPES=2);\n", nil},
		{"nested-function", "<?php\nfunction f(): void {\n    declare(strict_types=1);\n    return;\n    declare(strict_types=2);\n}\n", []string{"3:declareStrictTypes.notFirst"}},
		{"nested-method", "<?php\nclass C { function f(): void {\n    declare(strict_types=1);\n}}\n", []string{"3:declareStrictTypes.notFirst"}},
		{"unused-trait", "<?php\ntrait T { function f(): void {\n    declare(strict_types=1);\n}}\n", nil},
		{"integer-addition", "<?php\ndeclare(strict_types=1+0);\n", []string{"2:declareStrictTypes.value"}},
		{"after-return", "<?php\nreturn;\ndeclare(strict_types=1);\n", nil},
		{"second", "<?php\ndeclare(strict_types=1);\ndeclare(strict_types=0);\n", []string{"3:declareStrictTypes.notFirst"}},
		{"block", "<?php\ndeclare(strict_types=1) { echo 1; }\n", nil},
		{"colon", "<?php\ndeclare(strict_types=1): echo 1; enddeclare;\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(tc.source)
			nodes, parsed := syntax.ParseCompactForAnalysis(source)
			if len(parsed.Diagnostics) > 0 || syntax.Print(parsed.File.Root) != tc.source {
				t.Fatalf("parse/identity failure: %v", parsed.Diagnostics)
			}
			for level := 0; level <= 10; level++ {
				ctx := &AnalysisContext{Content: source, Parsed: parsed, AnalysisLevel: &level}
				issues := RunAnalysisRulesWithContext(tc.name+".php", nodes, ctx)
				var got []string
				for _, issue := range issues {
					if issue.Code != level0LanguageCode {
						continue
					}
					identifier := ""
					switch {
					case issue.Message == strictTypesNotFirst:
						identifier = "declareStrictTypes.notFirst"
					case strings.HasPrefix(issue.Message, "Declare strict_types must have 0 or 1 as its value,"):
						identifier = "declareStrictTypes.value"
					}
					if identifier != "" {
						got = append(got, fmt.Sprintf("%d:%s", issue.Line, identifier))
					}
				}
				if !slices.Equal(got, tc.want) {
					t.Fatalf("level %d: got %v, want %v", level, got, tc.want)
				}
			}
		})
	}
}

func TestDeclareStrictTypesConservativeBoundaries(t *testing.T) {
	for _, src := range []string{
		"<?php\nif ($condition) { declare(strict_types=1); }\n",
		"<?php\ndeclare(strict_types=1*0);\n",
	} {
		var issues []AnalysisIssue
		appendDeclareStrictTypesIssues("boundary.php", syntax.Parse([]byte(src)), &issues)
		if len(issues) > 0 {
			t.Fatalf("unverified scope reported a finding: %v", issues)
		}
	}
}
