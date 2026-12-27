package analyse

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ayanozturk/tusk/syntax"
)

type literalEntryLocation struct {
	code                       string
	line, col, endLine, endCol int
}

func TestLiteralEntryConditionLocationsAndLevels(t *testing.T) {
	for file, want := range map[string][]literalEntryLocation{
		"exhaustive-entry-disjunction.php": {
			{level4CertainStringIdentityCode, 7, 12, 7, 30},
			{level4ExhaustiveStringOrCode, 6, 12, 7, 30},
		},
		"remaining-entry-literal.php":         nil,
		"finite-literal-entry-clean.php":      nil,
		"finite-literal-entry-inline-var.php": nil,
	} {
		t.Run(file, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join("..", "testdata", "diagnostic-differential-level4", file))
			if err != nil {
				t.Fatal(err)
			}
			for _, level := range []int{3, 4, 5, 8} {
				expected := want
				if level < 4 {
					expected = nil
				}
				assertLiteralEntryLocations(t, file, source, level, nil, expected)
			}
		})
	}
}

func TestLiteralEntryConditionsExcludeUnprovenPrefixes(t *testing.T) {
	const source = `<?php
/** @param 'red'|'blue' $c */
function reference(&$c): bool { return $c === 'red' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function variadic(...$c): bool { return $c === 'red' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function defaultValue($c = 'green'): bool { return $c === 'red' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function possibleWrite($c): bool {
    extract(['c' => 'green']);
    return $c === 'red' || $c === 'blue';
}
/** @param 'red'|'blue' $c */
function differentNativeType(int $c): bool { return $c === 'red' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function repeated($c): bool { return $c === 'red' || $c === 'red'; }
/** @param 'red'|'blue' $c */
function loose($c): bool { return $c == 'red' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function textual($c): bool { return $c === 'red' or $c === 'blue'; }
/** @param 'red'|'blue' $c */
function embeddedWrite($c): bool { return ($c = 'red') === 'red' || $c === 'blue'; }
/** @param 'r|ed'|'blue' $c */
function pipeInLiteral($c): bool { return $c === 'r|ed' || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function interpolated($c): bool { return $c === "r{$c}" || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function escaped($c): bool { return $c === "r\x65d" || $c === 'blue'; }
/** @param 'red'|'blue' $c */
function assertionBeforeIf($c): bool {
    /** @var 'green' $c */
    if ($c === 'red') {
        return false;
    }
    return $c === 'blue';
}
/** @param 'red'|'blue' $c */
function assertionOnExit($c): bool {
    if ($c === 'red') {
        /** @var 'green' $c */
        return false;
    }
    return $c === 'blue';
}
`
	assertLiteralEntryLocations(t, "boundaries.php", []byte(source), 4, nil, nil)
}

func TestLiteralEntryConditionsCanBeDisabledSeparately(t *testing.T) {
	source := []byte("<?php\n/** @param 'red'|'blue' $c */\nfunction coverage($c): bool {\n    return $c === 'red' || $c === 'blue';\n}\n")
	assertLiteralEntryLocations(t, "disabled.php", source, 4, map[string]bool{
		level4ExhaustiveStringOrCode: true,
	}, []literalEntryLocation{{level4CertainStringIdentityCode, 4, 28, 4, 41}})
	assertLiteralEntryLocations(t, "disabled.php", source, 4, map[string]bool{
		level4CertainStringIdentityCode: true,
	}, []literalEntryLocation{{level4ExhaustiveStringOrCode, 4, 12, 4, 41}})
}

func TestLiteralEntryConditionsSkipRecoveringCST(t *testing.T) {
	const noSemicolon = `<?php
/** @param 'red'|'blue' $c */
function incompleteReturn($c): bool {
    return $c === 'red' || $c === 'blue'
}
`
	assertLiteralEntryLocations(t, "incomplete-return.php", []byte(noSemicolon), 4, nil, nil)
	const otherwiseValidReturn = `<?php
/** @param 'red'|'blue' $c */
function entryReturn($c): bool {
    return $c === 'red' || $c === 'blue';
}
function broken(
`
	source := []byte(otherwiseValidReturn)
	nodes, parsed := syntax.ParseCompactForAnalysis(source)
	if len(parsed.Diagnostics) == 0 {
		t.Fatal("expected recoverable parser diagnostic")
	}
	level := 4
	ctx := &AnalysisContext{AnalysisLevel: &level, Content: source, Parsed: parsed}
	for _, item := range RunAnalysisRulesWithContext("recovering.php", nodes, ctx) {
		if item.Code == level4ExhaustiveStringOrCode || item.Code == level4CertainStringIdentityCode {
			t.Fatalf("unexpected literal-entry issue on recovering CST: %#v", item)
		}
	}
}

func assertLiteralEntryLocations(t *testing.T, filename string, source []byte, level int, disabled map[string]bool, want []literalEntryLocation) {
	t.Helper()
	nodes, parsed := syntax.ParseCompactForAnalysis(source)
	if len(parsed.Diagnostics) != 0 {
		t.Fatalf("parse: %v", parsed.Diagnostics)
	}
	for _, cst := range []bool{false, true} {
		ctx := &AnalysisContext{AnalysisLevel: &level, DisabledIssueCodes: disabled}
		if cst {
			ctx.Content, ctx.Parsed = source, parsed
		}
		var got []literalEntryLocation
		for _, item := range RunAnalysisRulesWithContext(filename, nodes, ctx) {
			if item.Code == level4ExhaustiveStringOrCode || item.Code == level4CertainStringIdentityCode {
				got = append(got, literalEntryLocation{item.Code, item.Line, item.Column, item.EndLine, item.EndColumn})
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("CST=%t level=%d: got %#v; want %#v", cst, level, got, want)
		}
	}
}
