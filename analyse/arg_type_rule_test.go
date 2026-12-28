package analyse

import (
	"strings"
	"testing"

	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

func hasArgTypeIssue(issues []AnalysisIssue) bool {
	for _, iss := range issues {
		if iss.Code == "A.ARG.TYPE" {
			return true
		}
	}
	return false
}

func TestNullableNestedArrayArgumentListBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, expected, actual string
		accept                 bool
	}{
		{"nested compatible list", "array<int, string>|null", "list<string>", true},
		{"nested compatible nullable list", "?array<string>", "?list<string>", true},
		{"nested compatible nullable union", "null|array<string>", "list<string>|null", true},
		{"wrong key", "?array<string, string>", "list<string>", false},
		{"wrong element", "array<string>|null", "list<int>", false},
		{"other actual union", "?array<string>", "list<string>|int", false},
		{"other expected union", "array<string>|int", "list<string>", false},
		{"unrelated inner generic", "?array<string>", "Collection<string>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := GenericInstance{ClassName: "list", TypeArguments: []string{tc.actual}}
			if got := nullableArrayValueAcceptsList(tc.expected, actual, FileTypeContext{}, nil); got != tc.accept {
				t.Fatalf("compatibility of %s with %s = %v, want %v", tc.actual, tc.expected, got, tc.accept)
			}
		})
	}
}

func TestArgumentTypeRuleStartsAtPHPStanLevel5(t *testing.T) {
	const source = `<?php
function acceptInt(int $value): void {}
function run(): void { acceptInt('wrong'); }
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected argument type mismatch to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected argument type mismatch at level 5, got %#v", issues)
	}
}

func TestNullableArgumentMismatchStartsAtPHPStanLevel8(t *testing.T) {
	const source = `<?php
class User {}
function requireUser(User $user): void {}
function run(?User $user): void { requireUser($user); }
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 7); hasArgTypeIssue(issues) {
		t.Fatalf("nullable argument mismatch must stay silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("nullable argument mismatch should be reported at level 8, got %#v", issues)
	}
}

func TestFalseUnionArgumentMismatchStartsAtPHPStanLevel7(t *testing.T) {
	const source = `<?php
function requireDateTime(?DateTimeImmutable $date): void {}
function run(DateTimeImmutable|null|false $date): void { requireDateTime($date); }
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6); hasArgTypeIssue(issues) {
		t.Fatalf("a false-only extra union arm must stay silent through level 6, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 7); !hasArgTypeIssue(issues) {
		t.Fatalf("a false-only extra union arm should be reported at level 7, got %#v", issues)
	}
}

func TestArgumentTypesInferScalarArrayShapeOffsets(t *testing.T) {
	const source = `<?php
/**
 * @param array{count: int, label: 'ready', nested: array{active: bool}} $data
 */
function inspectShape(array $data): void {
    acceptInt($data['count']);
    acceptString($data['label']);
    acceptBool($data['nested']['active']);
    acceptString($data['count']);
}

function acceptInt(int $value): void {}
function acceptString(string $value): void {}
function acceptBool(bool $value): void {}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"shape.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 || !strings.Contains(mismatches[0].Message, "acceptString") {
		t.Fatalf("expected only the int-to-string shape offset mismatch, got %#v", mismatches)
	}
}

func TestArgumentTypesProjectValueOfFromArrayShapes(t *testing.T) {
	const source = `<?php
/** @param value-of<array{count: int, label: string}> $value */
function acceptProjectedValue($value): void {}
function run(): void {
    acceptProjectedValue(1);
    acceptProjectedValue('ready');
    acceptProjectedValue(true);
    acceptProjectedValue([]);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"value-of.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 2 {
		t.Fatalf("expected bool and array projection mismatches, got %#v", mismatches)
	}
}

func TestArgumentTypesEnforceNonEmptyString(t *testing.T) {
	const source = `<?php
/** @param non-empty-string $value */
function acceptNonEmpty(string $value): void {}
function acceptStringValue(string $value): void { acceptNonEmpty($value); }
function run(): void {
    acceptNonEmpty('ready');
    acceptNonEmpty('');
}

/** @param array{label: 'ready', blank: ''} $data */
function passShapeStrings(array $data): void {
    acceptNonEmpty($data['label']);
    acceptNonEmpty($data['blank']);
}
`
	files := map[string]string{"non-empty-string.php": source}
	issues := runAnalysisLevelOnFiles(t, files, 5)
	if !hasArgTypeIssue(issues) || len(filterNonEmptyArgTypeIssues(issues)) != 2 {
		t.Fatalf("expected empty literals to mismatch at level 5, got %#v", issues)
	}
	issues = runAnalysisLevelOnFiles(t, files, 7)
	if len(filterNonEmptyArgTypeIssues(issues)) != 3 {
		t.Fatalf("expected unrefined and empty strings to mismatch at level 7, got %#v", issues)
	}
}

func filterNonEmptyArgTypeIssues(issues []AnalysisIssue) []AnalysisIssue {
	var result []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			result = append(result, issue)
		}
	}
	return result
}

func TestArgumentTypeUsesRefinedPropertyPHPDoc(t *testing.T) {
	const source = `<?php
/** @param non-empty-string $value */
function requireNonEmpty(string $value): void {}

class Subscription {
	/** @var non-empty-string */
	private string $id = 'subscription';

	public function cancel(): void {
		requireNonEmpty($this->id);
	}
}

function invalidControl(): void {
	requireNonEmpty('');
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"property-phpdoc.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || !strings.Contains(argumentIssues[0].Message, "requireNonEmpty") {
		t.Fatalf("expected only the empty-string control to fail, got %#v", argumentIssues)
	}
}

func TestArgumentTypeUsesClassTemplateBoundAfterLocalAssertion(t *testing.T) {
	const source = `<?php
namespace App;
/** @template Tk of array-key */
final class Map {
    public function add(int|string $key): void {}
    public function removeAny(mixed $offset): void {
        if (!is_int($offset) && !is_string($offset)) { throw new \InvalidArgumentException(); }
        /** @var Tk $offset */
        $this->add($offset);
    }
    public function invalid(): void { $this->add(new \stdClass()); }
}

`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"template-bound.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 {
		t.Fatalf("expected class template bound to accept array-key assertion and reject object control, got %#v", argumentIssues)
	}
}

func TestPromotedPropertyUsesRefinedPHPDocType(t *testing.T) {
	const source = `<?php
/** @param positive-int $value */
function requirePositive(int $value): void {}

class Limit {
	/** @param positive-int $limit */
	public function __construct(private readonly int $limit) {}

	/** @return positive-int */
	public function value(): int {
		requirePositive($this->limit);
		return $this->limit;
	}
}

function invalidControl(): void {
	requirePositive(0);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"promoted-property-phpdoc.php": source}, 8)
	var argumentIssues, returnIssues []AnalysisIssue
	for _, issue := range issues {
		switch issue.Code {
		case "A.ARG.TYPE":
			argumentIssues = append(argumentIssues, issue)
		case "A.RETURN.TYPE":
			returnIssues = append(returnIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || len(returnIssues) != 0 {
		t.Fatalf("expected only the zero argument control to fail, got arguments %#v and returns %#v", argumentIssues, returnIssues)
	}
}

func TestInheritedExceptionConstructorUsesOverriddenSignature(t *testing.T) {
	files := map[string]string{
		"Psl/Exception/RuntimeException.php": `<?php
namespace Psl\Exception;
class RuntimeException extends \RuntimeException {}
`,
		"Psl/MIME/Exception/RuntimeException.php": `<?php
namespace Psl\MIME\Exception;
use Psl\Exception;
use Throwable;
interface ExceptionInterface {}
class RuntimeException extends Exception\RuntimeException implements ExceptionInterface {
	final protected function __construct(string $message, null|Throwable $previous = null) {
		parent::__construct($message, 0, $previous);
	}
}
`,
		"Psl/MIME/Exception/EncodingException.php": `<?php
namespace Psl\MIME\Exception;
use Throwable;
final class EncodingException extends RuntimeException {
	public static function wrap(Throwable $previous): self {
		return new self('failed', $previous);
	}

	public static function invalidControl(): self {
		return new self('failed', 42);
	}
}
`,
	}
	issues := runAnalysisLevelOnFiles(t, files, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || !strings.Contains(argumentIssues[0].Message, "EncodingException constructor argument 2") {
		t.Fatalf("expected only the invalid previous-exception control to fail, got %#v", argumentIssues)
	}
}

func TestBackedEnumCaseValueRefinesArgumentType(t *testing.T) {
	const source = `<?php
enum FrameType: int {
	case Data = 0;
	case Invalid = 256;
}

/** @param int<0, 255> $type */
function acceptFrameType(int $type): void {}

function run(): void {
	acceptFrameType(FrameType::Data->value);
	acceptFrameType(FrameType::Invalid->value);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"enum-case-value.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || !strings.Contains(argumentIssues[0].Message, "acceptFrameType") {
		t.Fatalf("expected only the out-of-range enum value to fail, got %#v", argumentIssues)
	}
}

func TestArgumentTypesEnforceNonEmptyArrayBoundaries(t *testing.T) {
	const source = `<?php
/** @param non-empty-array<int, int> $values */
function acceptNonEmptyArray(array $values): void {}
/** @param array<int, int> $values */
function acceptArray(array $values): void {}
/** @param array<int, int> $unknown */
function run(array $unknown): void {
    acceptNonEmptyArray([1]);
    acceptNonEmptyArray([]);
    acceptNonEmptyArray($unknown);
    acceptArray([]);
}
`
	files := map[string]string{"non-empty-array.php": source}
	issues := runAnalysisLevelOnFiles(t, files, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 1 {
		t.Fatalf("expected only the empty literal to mismatch non-empty-array at level 5, got %#v", issues)
	}
	issues = runAnalysisLevelOnFiles(t, files, 7)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 2 {
		t.Fatalf("expected empty and unrefined arrays to mismatch non-empty-array at level 7, got %#v", issues)
	}
}

func TestArgumentTypesEnforceIntegerRefinementBoundaries(t *testing.T) {
	const source = `<?php
/** @param positive-int $value */
function acceptPositive(int $value): void {}
/** @param non-negative-int $value */
function acceptNonNegative(int $value): void {}
/** @param int<1, 10> $value */
function acceptBounded(int $value): void {}
/** @param int $unknown */
function run(int $unknown): void {
    acceptPositive(1);
    acceptPositive(0);
    acceptPositive($unknown);
    acceptNonNegative(0);
    acceptBounded(5);
    acceptBounded(0);
    acceptBounded($unknown);
}

`
	files := map[string]string{"integer-refinements.php": source}
	issues := runAnalysisLevelOnFiles(t, files, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 2 {
		t.Fatalf("expected zero and out-of-range literals to mismatch at level 5, got %#v", issues)
	}
	issues = runAnalysisLevelOnFiles(t, files, 7)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 4 {
		t.Fatalf("expected out-of-range literals and unrefined ints to mismatch at level 7, got %#v", issues)
	}
}

func TestFunctionScopeUsesPHPDocParameterRefinementsAlongsideNativeTypes(t *testing.T) {
	const source = `<?php
/** @param positive-int $value */
function acceptPositive(int $value): void {}
/** @param positive-int|null $value */
function acceptPositiveOrNull(?int $value): void {}
/** @param positive-int $value */
function relayPositive(int $value): void { acceptPositive($value); }
/** @param positive-int|null $value */
function relayPositiveOrNull(?int $value): void { acceptPositiveOrNull($value); }
function relayUnrefined(int $value): void { acceptPositive($value); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"native-phpdoc-refinement.php": source}, 7)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 || mismatches[0].Line != 10 {
		t.Fatalf("expected native PHPDoc refinements to flow while unrefined int still mismatches, got %#v", mismatches)
	}
}

func TestGenericFunctionArgumentsUsePHPDocTemplateBounds(t *testing.T) {
	const source = `<?php
/**
 * @template T of int|float
 * @param T $value
 */
function acceptNumber(int|float $value): void {}
/**
 * @template T
 * @param T $value
 */
function acceptAny($value): void {}
acceptNumber(1);
acceptNumber(1.5);
acceptNumber('wrong');
acceptAny('any type');
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"generic-function-bound.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 || mismatches[0].Line != 14 {
		t.Fatalf("expected only the argument outside the function template bound to mismatch, got %#v", mismatches)
	}
}

func TestArgumentTypesPreserveNonEmptyLiteralAssignments(t *testing.T) {
	const source = `<?php
/** @param non-empty-string $value */
function acceptText(string $value): void {}
/** @param non-empty-array<int, int> $values */
function acceptValues(array $values): void {}
function run(): void {
    $text = 'ready';
    $values = [1];
    acceptText($text);
    acceptValues($values);
    $blank = '';
    $empty = [];
    acceptText($blank);
    acceptValues($empty);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"non-empty-assignments.php": source}, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 2 {
		t.Fatalf("expected only empty string and array assignments to mismatch, got %#v", issues)
	}
}

func TestArgumentTypesPreserveExactStringLiteralsThroughFlow(t *testing.T) {
	const source = `<?php
/** @param 'ready' $value */
function acceptReadyLiteral($value): void {}
/** @param 'ready'|'busy' $value */
function acceptReadyOrBusyLiteral($value): void {}
function assignments(bool $flag): void {
    $ready = 'ready';
    acceptReadyLiteral($ready);
    $busy = 'busy';
    acceptReadyLiteral($busy);
    if ($flag) { $joined = 'ready'; } else { $joined = 'busy'; }
    acceptReadyOrBusyLiteral($joined);
}
/** @param 'ready'|'busy' $value */
function narrowLiteralUnion($value): void {
    if ($value !== 'busy') { acceptReadyLiteral($value); }
    if ($value === 'busy') { acceptReadyLiteral($value); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"string-literal-flow.php": source}, 5)
	if got := countIssuesWithCode(issues, "A.ARG.TYPE"); got != 2 {
		t.Fatalf("expected direct and branch-narrowed wrong literals to mismatch, got %#v", issues)
	}
}

func TestArgumentTypesNarrowEmptyStringComparisons(t *testing.T) {
	const source = `<?php
/** @param non-empty-string $value */
function acceptNonEmpty(string $value): void {}
function run(?string $value): void {
    if (is_string($value) && $value !== '') {
        acceptNonEmpty($value);
    }
    if (is_string($value) && $value === '') {
        acceptNonEmpty($value);
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"empty-string-narrowing.php": source}, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 1 {
		t.Fatalf("expected only the empty-string branch to mismatch non-empty-string, got %#v", issues)
	}
}

func TestArgumentTypesNarrowIntegerSignComparisons(t *testing.T) {
	const source = `<?php
/** @param positive-int $value */
function positive(int $value): void {}
/** @param non-negative-int $value */
function nonNegative(int $value): void {}
/** @param negative-int $value */
function negative(int $value): void {}
/** @param non-positive-int $value */
function nonPositive(int $value): void {}
function greaterThanZero(int $value): void {
    if ($value > 0) { positive($value); } else { nonPositive($value); }
}

function atLeastZero(int $value): void {
    if ($value >= 0) { nonNegative($value); } else { negative($value); }
}
function lessThanZero(int $value): void {
    if ($value < 0) { negative($value); } else { nonNegative($value); }
}
function atMostZero(int $value): void {
    if ($value <= 0) { nonPositive($value); } else { positive($value); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-sign-narrowing.php": source}, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 0 {
		t.Fatalf("expected zero-comparison branches to satisfy their integer sign refinements, got %#v", issues)
	}
}

func TestArgumentTypesNarrowIntegerBoundComparisons(t *testing.T) {
	const source = `<?php
/** @param int<1, 10> $value */
function oneToTen(int $value): void {}
/** @param int<-10, -1> $value */
function minusTenToMinusOne(int $value): void {}
function bounded(int $value): void {
    if ($value >= 1 && $value <= 10) { oneToTen($value); }
    if ($value <= -1 && $value >= -10) { minusTenToMinusOne($value); }
    if (1 <= $value && 10 >= $value) { oneToTen($value); }
}
function falseBranch(int $value): void {
    if ($value > 10) { return; } else { oneToTen($value); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-bound-narrowing.php": source}, 5)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 0 {
		t.Fatalf("expected bounded comparison branches to satisfy their integer ranges, got %#v", issues)
	}
}

func TestArgumentTypesJoinEnumUnwrappingAcrossImplicitElse(t *testing.T) {
	const source = `<?php
	enum Month: int { case January = 1; }
function requireInt(int $value): void {}
function direct(Month|int $month): void { requireInt($month); }
function useMonth(Month|int $month): void {
	if ($month instanceof Month) {
		$month = $month->value;
	}
	requireInt($month);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"enum-join.php": source}, 8)
	if got := len(filterNonEmptyArgTypeIssues(issues)); got != 1 {
		t.Fatalf("expected only the unrefined enum/int union control to report, got %#v", issues)
	}
}

func TestArgumentTypesPreserveIntegerRefinementsThroughAssignments(t *testing.T) {
	const source = `<?php
/** @param int<5, 5> $value */
function exactlyFive(int $value): void {}
/** @param int<1, 10> $value */
function oneToTen(int $value): void {}
function clean(): void {
    $literal = 5;
    exactlyFive($literal);
    $literalCopy = $literal;
    exactlyFive($literalCopy);
}
function narrowed(int $value): void {
    if ($value >= 1 && $value <= 10) {
        $copy = $value;
        oneToTen($copy);
    }
}
function mismatch(): void {
    $literal = 4;
    exactlyFive($literal);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-assignment-refinement.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 {
		t.Fatalf("expected only the non-matching integer literal assignment to fail, got %#v", issues)
	}
}

func TestArgumentTypesPreservePHPDocStringLiteralsThroughAssignments(t *testing.T) {
	const source = `<?php
/** @param 'red'|'blue' $color */
function acceptColor($color): void {}
/** @param key-of<array{red: int, blue: int}> $key */
function acceptKey($key): void {}
function clean(): void {
    $color = 'red';
    acceptColor('blue');
    acceptColor($color);
    acceptKey('red');
}
function mismatch(): void {
    $color = 'green';
    acceptColor('green');
    acceptColor($color);
    acceptKey('green');
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"string-literal-refinement.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 3 {
		t.Fatalf("expected only the out-of-union literals and their assigned value to fail, got %#v", issues)
	}
}

func TestArgumentTypesNarrowExactStringLiteralBranches(t *testing.T) {
	const source = `<?php
/** @param 'red' $color */
function acceptRed($color): void {}
/** @param 'blue' $color */
function acceptBlue($color): void {}
/** @param 'red'|'blue' $color */
function check($color, bool $enabled): void {
    if ($color === 'red') { acceptRed($color); } else { acceptBlue($color); }
    if ($color !== 'red') { acceptBlue($color); } else { acceptRed($color); }
    if ($enabled && $color === 'red') { acceptRed($color); }
}

/** @param 'red'|'blue' $color */
function mismatch($color): void {
    if ($color === 'red') { acceptBlue($color); } else { acceptRed($color); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"string-literal-branch.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 2 {
		t.Fatalf("expected only the two deliberately reversed literal branches to fail, got %#v", issues)
	}
}

func TestArgumentTypesNarrowExactStringDisjunctionsAndJoins(t *testing.T) {
	nodes := parsePHPForLevel0(t, `<?php if ($color === 'red' || $color === 'blue') {}`)
	var condition ast.Node
	for _, node := range nodes {
		if conditional, ok := node.(*ast.IfNode); ok {
			condition = conditional.Condition
			break
		}
	}
	if condition == nil {
		t.Fatal("expected an if condition")
	}
	scope := newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{})
	scope.setVariable("color", ParseType("'red'|'blue'|'green'"))
	narrowed := variablesTypedWhenTrue(condition, scope)["color"]
	if !narrowed.Accepts(ParseType("'red'|'blue'")) || narrowed.Accepts(ParseType("'green'")) {
		t.Fatalf("OR true path should narrow to red|blue, got %s", narrowed.dnfString())
	}

	outer := newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{})
	low, high := newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{}), newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{})
	low.setVariable("value", ParseType("1"))
	high.setVariable("value", ParseType("10"))
	joinFallthroughVariableTypes(outer, []*functionScope{low, high})
	joined, _ := outer.variable("value")
	if !ParseType("int<1,10>").Accepts(joined) || joined.Accepts(ParseType("11")) {
		t.Fatalf("integer branch join should widen to the inclusive 1..10 interval, got %s", joined.dnfString())
	}

	boundary := newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{})
	unbounded := newFunctionScope(nil, &ast.FunctionNode{}, FileTypeContext{})
	unbounded.setVariable("value", ParseType("int"))
	joinFallthroughVariableTypes(boundary, []*functionScope{low, unbounded})
	boundaryType, _ := boundary.variable("value")
	if ParseType("int<1,10>").Accepts(boundaryType) {
		t.Fatalf("an unbounded branch must keep the joined integer type broad, got %s", boundaryType.dnfString())
	}
}

func TestUnboundContravariantClassTemplateParameterRemainsMixedForArguments(t *testing.T) {
	const source = `<?php
/** @template-contravariant Tin */
class GenericSearch {
    /** @param Tin $value */
    public function search($value): void {}
}

function run(GenericSearch $search): void { $search->search(1); }
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"generic.php": source}, 5); hasArgTypeIssue(issues) {
		t.Fatalf("an unbound class template should accept an unconstrained argument, got %#v", issues)
	}
}

func TestMethodTemplateParametersUseTheirDeclaredBounds(t *testing.T) {
	const source = `<?php
class GenericSearch {
    /** @template Tin @param Tin $value */
    public function search($value): void {}
}
class BoundedSearch {
    /** @template Tin of string @param Tin $value */
    public function search($value): void {}
}
function run(GenericSearch $generic, BoundedSearch $bounded): void {
    $generic->search(1);
    $bounded->search(1);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"method-template.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 || !strings.Contains(mismatches[0].Message, "expects string") {
		t.Fatalf("expected only the value outside the method-template bound to mismatch, got %#v", mismatches)
	}
}

func analysePHPArgTypesWithProject(t *testing.T, code string) []AnalysisIssue {
	t.Helper()
	nodes, diags := syntax.ParseAST([]byte(code))
	if len(diags) > 0 {
		t.Fatalf("parser errors: %v", diags)
	}
	project := BuildProjectIndex(map[string][]ast.Node{"test.php": nodes})
	ctx := &AnalysisContext{Resolver: project}
	return (&ArgumentTypeRule{}).CheckIssues(nodes, "test.php", ctx)
}

func TestMethodArgumentTypeMismatch(t *testing.T) {
	php := `<?php
    class Example {
        public function takesInt(int $count): void {
        }

        public function run(): void {
            $this->takesInt("bad");
        }
    }`
	issues := analysePHP(t, php)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected A.ARG.TYPE issue for string passed to int parameter, got: %#v", issues)
	}
}

func TestMethodArgumentTypeCompatible(t *testing.T) {
	php := `<?php
    class Example {
        public function takesFloat(float $value): void {
        }

        public function run(): void {
            $this->takesFloat(1);
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for int passed to float parameter, got: %#v", issues)
	}
}

func TestSelfParameterAcceptsSameClassFromOutsideCaller(t *testing.T) {
	files := map[string]string{
		"status.php": `<?php
enum CoverageRequestStatus: string
{
    case OPEN = 'open';
    case CLAIMED = 'claimed';

    public function canTransitionTo(self $newStatus): bool
    {
        return true;
    }
}

final class StatusList
{
    public function merge(self $other): self
    {
        return $other;
    }
}

function transition(CoverageRequestStatus $from, CoverageRequestStatus $to): void
{
    $from->canTransitionTo($to);
}

function mergeLists(StatusList $left, StatusList $right): StatusList
{
    return $left->merge($right);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected self-parameter calls to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected same-class self parameter to accept the callee type, got %#v", issues)
	}
}

func TestSelfParameterRejectsUnrelatedType(t *testing.T) {
	files := map[string]string{
		"status.php": `<?php
enum CoverageRequestStatus: string
{
    case OPEN = 'open';

    public function canTransitionTo(self $newStatus): bool
    {
        return true;
    }
}

function transition(CoverageRequestStatus $from): void
{
    $from->canTransitionTo('claimed');
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected self-parameter mismatch to remain silent at level 4, got %#v", issues)
	}
	issues := runAnalysisLevelOnFiles(t, files, 5)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected string passed to self parameter to report A.ARG.TYPE, got %#v", issues)
	}
}

func TestParentParameterAcceptsParentInstanceFromOutsideCaller(t *testing.T) {
	files := map[string]string{
		"tree.php": `<?php
class BaseNode {}

class ChildNode extends BaseNode
{
    public function attach(parent $node): void {}
}

function attach(ChildNode $child, BaseNode $base): void
{
    $child->attach($base);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected parent parameter to accept the declaring class parent, got %#v", issues)
	}
}

func TestGenericCollectionParameterAcceptsArrayCollection(t *testing.T) {
	files := map[string]string{
		"users.php": `<?php
namespace Doctrine\Common\Collections;

/**
 * @template TKey of array-key
 * @template T
 */
interface Collection {}

/**
 * @template TKey of array-key
 * @template T
 * @implements Collection<TKey, T>
 */
class ArrayCollection implements Collection {}

class User {}

class Holder
{
    /** @param Collection<string, User> $users */
    public function setUsers($users): void {}
}

function run(Holder $holder): void
{
    $holder->setUsers(new ArrayCollection());
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected ArrayCollection to satisfy Collection<string, User>, got %#v", issues)
	}
}

func TestUnboundTemplateReturnDoesNotInventClasses(t *testing.T) {
	files := map[string]string{
		"input.php": `<?php
/**
 * @template TInput of string|int|float|bool|null
 */
final class InputBag
{
    /**
     * @template TDefault of string|int|float|bool|null
     * @param TDefault $default
     * @return TDefault|TInput
     */
    public function get(string $key, mixed $default = null): string|int|float|bool|null
    {
        return $default;
    }
}

function useDate(InputBag $query): void
{
    $date = $query->get('date');
    if (is_string($date)) {
        echo (new \DateTime($date))->format('c');
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected template-return DateTime construction to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected unbound TDefault|TInput not to become fake classes, got %#v", issues)
	}
}

func TestInputBagQueryGetWithStringDefaultIsString(t *testing.T) {
	files := map[string]string{
		"http.php": `<?php
namespace Symfony\Component\HttpFoundation;

/**
 * @template TInput of string|int|float|bool|null
 */
final class InputBag
{
    /**
     * @template TDefault of string|int|float|bool|null
     * @param TDefault $default
     * @return TDefault|TInput
     */
    public function get(string $key, mixed $default = null): string|int|float|bool|null
    {
        return $default;
    }
}

class Request
{
    /** @var InputBag<string> */
    public InputBag $query;
}
`,
		"app.php": `<?php
use Symfony\Component\HttpFoundation\Request;

function takesString(string $value): void {}

function search(Request $request): void
{
    takesString($request->query->get('search', ''));
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected InputBag<string>::get with string default to be string, got %#v", issues)
	}
}

func TestCollectionFilterAcceptsArrowFunction(t *testing.T) {
	files := map[string]string{
		"collection.php": `<?php
class Collection
{
    public function filter(Closure $p): void {}
}

function run(Collection $items): void
{
    $items->filter(static fn($item) => true);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected arrow function to satisfy Closure, got %#v", issues)
	}
}

func TestCollectionFilterRejectsString(t *testing.T) {
	files := map[string]string{
		"collection.php": `<?php
class Collection
{
    public function filter(Closure $p): void {}
}

function run(Collection $items): void
{
    $items->filter('strlen');
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected Closure mismatch to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected string not to satisfy Closure, got %#v", issues)
	}
}

func TestAssignmentVarDocMakesNullableUserAccepted(t *testing.T) {
	files := map[string]string{
		"user.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        /** @var User $user */
        $user = $this->getUser();
        $this->takesUser($user);
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected assignment @var User to accept getUser() result, got %#v", issues)
	}
}

func TestAssignmentVarDocStandaloneAssertion(t *testing.T) {
	files := map[string]string{
		"user.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        $user = $this->getUser();
        /** @var User $user */
        $this->takesUser($user);
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected standalone @var User to refine later argument, got %#v", issues)
	}
}

func TestNullableUserWithoutVarDocIsRejected(t *testing.T) {
	files := map[string]string{
		"user.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        $user = $this->getUser();
        $this->takesUser($user);
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable User mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable User without @var to mismatch at level 8, got %#v", issues)
	}
}

func TestStaticMethodNullableReturnIsCheckedAsArgument(t *testing.T) {
	files := map[string]string{
		"composer.php": `<?php
namespace Composer {
    final class InstalledVersions
    {
        public static function getPrettyVersion(string $packageName): ?string
        {
            return null;
        }
    }
}

namespace App {
    function requireVersion(string $version): void {}

    function passComposerVersion(): void
    {
        requireVersion(\Composer\InstalledVersions::getPrettyVersion('vendor/package'));
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("static nullable return should remain unchecked through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected static nullable return to mismatch string parameter at level 8, got %#v", issues)
	}
}

func TestWrongNamedVarDocDoesNotRefineAssignedVariable(t *testing.T) {
	files := map[string]string{
		"user.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        /** @var User $other */
        $user = $this->getUser();
        $this->takesUser($user);
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected @var on a different variable not to silence nullable User at level 8, got %#v", issues)
	}
}

func TestConditionalCreateFormReturnIsFormInterface(t *testing.T) {
	files := map[string]string{
		"controller.php": `<?php
namespace Symfony\Bundle\FrameworkBundle\Controller;

use Symfony\Component\Form\FormInterface;

class AbstractController
{
    /**
     * @return ($type is class-string<FormFlowTypeInterface> ? FormFlowInterface : FormInterface)
     */
    protected function createForm(string $type, mixed $data = null, array $options = []): FormInterface
    {
        throw new \RuntimeException('stub');
    }
}
`,
		"form.php": `<?php
namespace Symfony\Component\Form;
interface FormInterface {}
`,
		"app.php": `<?php
use Symfony\Bundle\FrameworkBundle\Controller\AbstractController;
use Symfony\Component\Form\FormInterface;

class SearchType {}

class Demo extends AbstractController
{
    public function takesForm(FormInterface $form): void {}

    public function run(): void
    {
        $this->takesForm($this->createForm(SearchType::class));
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected conditional createForm return to be FormInterface, got %#v", issues)
	}
}

func TestConditionalCreateFormReturnRejectsString(t *testing.T) {
	files := map[string]string{
		"controller.php": `<?php
namespace Symfony\Bundle\FrameworkBundle\Controller;

use Symfony\Component\Form\FormInterface;

class AbstractController
{
    /**
     * @return ($type is class-string<FormFlowTypeInterface> ? FormFlowInterface : FormInterface)
     */
    protected function createForm(string $type): FormInterface
    {
        throw new \RuntimeException('stub');
    }
}
`,
		"form.php": `<?php
namespace Symfony\Component\Form;
interface FormInterface {}
`,
		"app.php": `<?php
use Symfony\Bundle\FrameworkBundle\Controller\AbstractController;

class Demo extends AbstractController
{
    public function takesString(string $value): void {}

    public function run(): void
    {
        $this->takesString($this->createForm('SearchType'));
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected FormInterface vs string to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected FormInterface not to satisfy string, got %#v", issues)
	}
}

func TestConditionalPHPDocFunctionAndMethodReturnsSelectCallBranches(t *testing.T) {
	const source = `<?php
function acceptConditionalInt(int $value): void {}
function acceptConditionalString(string $value): void {}
function acceptConditionalUnion(int|string $value): void {}

/**
 * @param bool $asInt
 * @return ($asInt is true ? int : string)
 */
function conditionalFunction($asInt) {
    return $asInt ? 1 : 'text';
}

class ConditionalProvider {
    /**
     * @param bool $asInt
     * @return ($asInt is true ? int : string)
     */
    public function value($asInt) {
        return $asInt ? 1 : 'text';
    }
}

function verifyConditionalReturns(bool $unknown): void {
    $provider = new ConditionalProvider();
    acceptConditionalInt(conditionalFunction(true));
    acceptConditionalString(conditionalFunction(false));
    acceptConditionalString($provider->value(false));
    acceptConditionalUnion(conditionalFunction($unknown));
    acceptConditionalString(conditionalFunction(true));
    acceptConditionalInt($provider->value(false));
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"conditional-calls.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, found := range issues {
		if found.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, found)
		}
	}
	if len(mismatches) != 2 {
		t.Fatalf("expected the wrong function and method call branches to fail, got %#v", issues)
	}
}

func TestInterfaceDispatchTemplateAcceptsEvent(t *testing.T) {
	files := map[string]string{
		"dispatcher.php": `<?php
namespace Symfony\Contracts\EventDispatcher;

interface EventDispatcherInterface
{
    /**
     * @template T of object
     * @param T $event
     * @return T
     */
    public function dispatch(object $event, ?string $eventName = null): object;
}
`,
		"app.php": `<?php
use Symfony\Contracts\EventDispatcher\EventDispatcherInterface;

class PolicyCreatedEvent {}

function emit(EventDispatcherInterface $dispatcher): void
{
    $dispatcher->dispatch(new PolicyCreatedEvent());
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected interface @template T dispatch to accept an event object, got %#v", issues)
	}
}

func TestNegatedIsStringOrEarlyReturnNarrowsToString(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
function parseCalendarDate(string $value): void {}

function run(?string $start, ?string $end): void
{
    if (!is_string($start) || !is_string($end)) {
        return;
    }
    parseCalendarDate($start);
    parseCalendarDate($end);
}

function parseDateTime(?string $dateString): void
{
    if (!is_string($dateString) || $dateString === '') {
        return;
    }
    echo (new \DateTime($dateString))->format('c');
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected !is_string || !is_string early return to narrow both to string, got %#v", issues)
	}
}

func TestForeignPropertyInstanceofNarrowsArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class CompanyTeamHealthOverview {}
class View {
    public ?CompanyTeamHealthOverview $companyHealthOverview = null;
}
function createCompanyRows(CompanyTeamHealthOverview $overview): void {}
function run(View $view): void
{
    if ($view->companyHealthOverview instanceof CompanyTeamHealthOverview) {
        createCompanyRows($view->companyHealthOverview);
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected $view->prop instanceof T to narrow that property, got %#v", issues)
	}
}

func TestThisPropertyInstanceofNarrowsArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class CompanyTeamHealthOverview {}
class Focus {
    public function issueCountForOverview(CompanyTeamHealthOverview $overview): int { return 0; }
}
class Host {
    public ?CompanyTeamHealthOverview $companyHealthOverview = null;
    public function run(Focus $focus): void
    {
        if ($this->companyHealthOverview instanceof CompanyTeamHealthOverview) {
            $focus->issueCountForOverview($this->companyHealthOverview);
        }
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected $this->prop instanceof T to narrow that property, got %#v", issues)
	}
}

func TestMissingPropertyInstanceofStillRejectsNullable(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class CompanyTeamHealthOverview {}
class View {
    public ?CompanyTeamHealthOverview $companyHealthOverview = null;
}
function createCompanyRows(CompanyTeamHealthOverview $overview): void {}
function run(View $view): void
{
    createCompanyRows($view->companyHealthOverview);
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable CompanyTeamHealthOverview mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable CompanyTeamHealthOverview without instanceof guard to mismatch at level 8, got %#v", issues)
	}
}

func TestForeignPropertyTruthyNarrowsArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class Request {
    public ?string $targetDateIso = null;
}
function run(Request $request): void
{
    if ($request->targetDateIso) {
        echo (new \DateTimeImmutable($request->targetDateIso))->format('c');
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected truthy $request->prop to narrow nullable property to string, got %#v", issues)
	}
}

func TestForeignPropertyNullCheckNarrowsArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class Request {
    public ?string $targetDateIso = null;
}
function run(Request $request): void
{
    if ($request->targetDateIso !== null) {
        echo (new \DateTimeImmutable($request->targetDateIso))->format('c');
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected $request->prop !== null to narrow nullable property to string, got %#v", issues)
	}
}

func TestForeignPropertyWithoutGuardStillRejectsNullable(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class Request {
    public ?string $targetDateIso = null;
}
function run(Request $request): void
{
    echo (new \DateTimeImmutable($request->targetDateIso))->format('c');
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable string property mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable string property without guard to mismatch at level 8, got %#v", issues)
	}
}

func TestWhileNullCheckNarrowsArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class Task {
    public function parent(): ?Task { return null; }
}
function sumChildren(Task $task): void {}
function run(Task $task): void
{
    $current = $task->parent();
    $depth = 0;
    while ($current !== null && $depth < 64) {
        sumChildren($current);
        $current = $current->parent();
        $depth++;
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected while ($current !== null) to narrow nullable Task, got %#v", issues)
	}
}

func TestWhileWithoutNullCheckStillRejectsNullable(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class Task {
    public function parent(): ?Task { return null; }
}
function sumChildren(Task $task): void {}
function run(Task $task): void
{
    sumChildren($task->parent());
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable Task mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable Task without while null guard to mismatch at level 8, got %#v", issues)
	}
}

func TestFalseTernaryStripsFalseFromArgument(t *testing.T) {
	files := map[string]string{"app.php": `<?php
function makeDue(?\DateTimeImmutable $due): ?\DateTimeImmutable { return $due; }
function run(\DateTimeImmutable|null|false $dueDate): void
{
    $actual = $dueDate === false ? new \DateTimeImmutable() : $dueDate;
    makeDue($actual);
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected false ternary to strip false from DateTimeImmutable|null|false, got %#v", issues)
	}
}

func TestFalseUnionWithoutTernaryStillRejects(t *testing.T) {
	files := map[string]string{"app.php": `<?php
function makeDue(?\DateTimeImmutable $due): ?\DateTimeImmutable { return $due; }
function run(\DateTimeImmutable|null|false $dueDate): void
{
    makeDue($dueDate);
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 6); hasArgTypeIssue(issues) {
		t.Fatalf("expected DateTimeImmutable|null|false mismatch to remain silent through level 6, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); !hasArgTypeIssue(issues) {
		t.Fatalf("expected DateTimeImmutable|null|false without ternary guard to mismatch at level 7, got %#v", issues)
	}
}

func TestNativeNullableParamKeepsNullWhenPHPDocOmitsIt(t *testing.T) {
	files := map[string]string{"app.php": `<?php
namespace OTPHP;

class TOTP {
    /**
     * @param 0|positive-int $timestamp
     */
    public function verify(string $otp, null|int $timestamp = null): bool { return true; }
}

function run(TOTP $totp, string $token): void
{
    $totp->verify($token, null);
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected native null|int param to accept null when PHPDoc omits it, got %#v", issues)
	}
}

func TestPHPDocIntParamStillRejectsString(t *testing.T) {
	files := map[string]string{"app.php": `<?php
namespace OTPHP;

class TOTP {
    /**
     * @param 0|positive-int $timestamp
     */
    public function verify(string $otp, null|int $timestamp = null): bool { return true; }
}

function run(TOTP $totp, string $token): void
{
    $totp->verify($token, 'nope');
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected PHPDoc int param mismatch to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected string passed to PHPDoc 0|positive-int param to mismatch, got %#v", issues)
	}
}

func TestVarDocNarrowsArgumentInsideSwitch(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        /** @var User $user */
        $user = $this->getUser();
        $action = 'go';
        switch ($action) {
            case 'go':
                $this->takesUser($user);
                break;
        }
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected assignment @var User to narrow inside switch case, got %#v", issues)
	}
}

func TestVarDocMismatchInsideSwitchStillRejects(t *testing.T) {
	files := map[string]string{"app.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(): void
    {
        $action = 'go';
        switch ($action) {
            case 'go':
                $this->takesUser($this->getUser());
                break;
        }
    }
}
`}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable User mismatch inside switch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable User without @var inside switch to mismatch at level 8, got %#v", issues)
	}
}

func TestVarDocAfterTerminatingIfNarrowsArgument(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class User {}

class Controller
{
    public function getUser(): ?User
    {
        return null;
    }

    public function takesUser(User $user): void
    {
    }

    public function run(array $items): void
    {
        if (empty($items)) {
            return;
        }
        /** @var User $user */
        $user = $this->getUser();
        $result = 0;
        switch ('go') {
            case 'go':
                $this->takesUser($user);
                break;
        }
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected assignment @var User after terminating if to narrow inside switch case, got %#v", issues)
	}
}

func TestVarDocFQCNAfterTerminatingIfNarrowsInheritedGetUser(t *testing.T) {
	files := map[string]string{
		"user.php": `<?php
namespace App\Entity;

class User {}
`,
		"app.php": `<?php
namespace App\Module;

use App\Entity\User;

class Base
{
    protected function getUser(): ?User
    {
        return null;
    }
}

class Host extends Base
{
    public function takesUser(User $user): void
    {
    }

    public function run(array $items): void
    {
        if (empty($items)) {
            return;
        }
        /** @var \App\Entity\User $user */
        $user = $this->getUser();
        switch ('go') {
            case 'go':
                $this->takesUser($user);
                break;
        }
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected FQCN @var User after terminating if to narrow inherited getUser() inside switch case, got %#v", issues)
	}
}

func TestFalsyAssignInitNarrowsNullableObject(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class ResetPassword {}
function save(ResetPassword $reset): void {}
function findReset(): ?ResetPassword { return null; }
function run(): void
{
    $passwordReset = findReset();
    if (!$passwordReset) {
        $passwordReset = new ResetPassword();
    }
    save($passwordReset);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected if (!$x) { $x = new } to fill nullable object, got %#v", issues)
	}
}

func TestMissingFalsyAssignInitStillRejectsNullable(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class ResetPassword {}
function save(ResetPassword $reset): void {}
function findReset(): ?ResetPassword { return null; }
function run(): void
{
    $passwordReset = findReset();
    save($passwordReset);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable ResetPassword mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable ResetPassword without falsy assign init to mismatch at level 8, got %#v", issues)
	}
}

func TestFalseEqualityAssignInitNarrowsInt(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
function takeInt(int $n): void {}
/** @return int|false */
function fileSize() { return false; }
function run(): void
{
    $fileSize = fileSize();
    if ($fileSize === false) {
        $fileSize = 0;
    }
    takeInt($fileSize);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected if ($x === false) { $x = 0 } to narrow int|false to int, got %#v", issues)
	}
}

func TestShortTernaryNarrowsFalseFromTruthyResult(t *testing.T) {
	const source = `<?php
function acceptsNullableDateTime(?DateTime $date): void {}
function run(): void
{
    acceptsNullableDateTime(DateTime::createFromFormat('!Y-m-d', '2026-01-02') ?: null);
}
function runWithoutFallback(): void
{
    acceptsNullableDateTime(DateTime::createFromFormat('!Y-m-d', '2026-01-02'));
}
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5); hasArgTypeIssue(issues) {
		t.Fatalf("a short ternary must exclude false from the truthy result, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 7); !hasArgTypeIssue(issues) {
		t.Fatalf("an unguarded DateTime|false value should remain incompatible at level 7, got %#v", issues)
	}
}

func TestPHPUnitAssertNotFalseNarrowsArgumentType(t *testing.T) {
	const source = `<?php
namespace PHPUnit\Framework {
    class Assert {
        /** @phpstan-assert !false $actual */
        public static function assertNotFalse(mixed $actual): void {}
    }
}

namespace App {
    function acceptsDateTime(\DateTime $date): void {}
    function run(\DateTime|false $date): void
    {
        \PHPUnit\Framework\Assert::assertNotFalse($date);
        acceptsDateTime($date);
    }
}
`
	if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5); hasArgTypeIssue(issues) {
		t.Fatalf("assertNotFalse must remove false from the argument type, got %#v", issues)
	}
}

func TestNullsafePropertyGuardNarrowsReceiver(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class PreferenceFitScore
{
    public bool $hasPreferences = false;
}

function createPreferenceFitBadge(PreferenceFitScore $fit): void {}

function run(?PreferenceFitScore $preferenceFit): void
{
    if ($preferenceFit?->hasPreferences) {
        createPreferenceFitBadge($preferenceFit);
    }
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected truthy nullsafe property to narrow receiver to non-null, got %#v", issues)
	}
}

func TestMissingNullsafePropertyGuardStillRejectsNullable(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class PreferenceFitScore
{
    public bool $hasPreferences = false;
}

function createPreferenceFitBadge(PreferenceFitScore $fit): void {}

function run(?PreferenceFitScore $preferenceFit): void
{
    createPreferenceFitBadge($preferenceFit);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable PreferenceFitScore mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable PreferenceFitScore without nullsafe guard to mismatch at level 8, got %#v", issues)
	}
}

func TestEntityManagerFindClassStringBindsEntityType(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class Subscription {}

interface ObjectRepository
{
    /**
     * @param string $className
     * @phpstan-param class-string<T> $className
     * @return object|null
     * @phpstan-return T|null
     * @template T of object
     */
    public function find(string $className, mixed $id): object|null;
}

function notify(Subscription $subscription): void {}

function run(ObjectRepository $em): void
{
    $subscription = $em->find(Subscription::class, 1);
    if (!$subscription) {
        return;
    }
    notify($subscription);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected find(Subscription::class) after null check to be Subscription, got %#v", issues)
	}
}

func TestContainerGetStringIdFallsBackToObjectNull(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class UserRepository {}

interface ContainerInterface
{
    /**
     * @param string $id
     * @phpstan-param class-string<T> $id
     * @return object|null
     * @phpstan-return T|null
     * @template T of object
     */
    public function get(string $id): ?object;
}

function notify(UserRepository $repo): void {}

function run(ContainerInterface $container): void
{
    notify($container->get('app.user_repository'));
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected get('app.user_repository') to mismatch UserRepository with object|null, got %#v", issues)
	}
}

func TestContainerGetClassStringAfterNullCheckStillClean(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class UserRepository {}

interface ContainerInterface
{
    /**
     * @param string $id
     * @phpstan-param class-string<T> $id
     * @return object|null
     * @phpstan-return T|null
     * @template T of object
     */
    public function get(string $id): ?object;
}

function notify(UserRepository $repo): void {}

function run(ContainerInterface $container): void
{
    $repo = $container->get(UserRepository::class);
    if (!$repo) {
        return;
    }
    notify($repo);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected get(UserRepository::class) after null check to be UserRepository, got %#v", issues)
	}
}

func TestEntityManagerFindWithoutNullCheckStillRejectsNullable(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
class Subscription {}

interface ObjectRepository
{
    /**
     * @param string $className
     * @phpstan-param class-string<T> $className
     * @return object|null
     * @phpstan-return T|null
     * @template T of object
     */
    public function find(string $className, mixed $id): object|null;
}

function notify(Subscription $subscription): void {}

function run(ObjectRepository $em): void
{
    notify($em->find(Subscription::class, 1));
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable find() mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected find() without null check to mismatch at level 8, got %#v", issues)
	}
}

func TestIsStringAndNonEmptyTernaryIsIntOrNullNotBool(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
function take(?int $n): void {}

function run(mixed $x): void
{
    take(is_string($x) && $x !== '' ? (int)$x : null);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected is_string && !== '' ternary to be int|null, not bool, got %#v", issues)
	}
}

func TestMissingIsStringGuardStillRejectsNullableString(t *testing.T) {
	files := map[string]string{
		"app.php": `<?php
function parseCalendarDate(string $value): void {}

function run(?string $start): void
{
    parseCalendarDate($start);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 7); hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable string mismatch to remain silent through level 7, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 8); !hasArgTypeIssue(issues) {
		t.Fatalf("expected nullable string without is_string guard to mismatch at level 8, got %#v", issues)
	}
}

func TestPHPDocTypeAliasParameterAcceptsArray(t *testing.T) {
	files := map[string]string{
		"overview.php": `<?php
namespace App\VO;

class ManagerSummary {}

/**
 * @phpstan-type ManagerSummaries list<ManagerSummary>
 */
final readonly class CompanyOverview
{
    /** @param ManagerSummaries $managers */
    public function __construct(public array $managers) {}
}
`,
		"caller.php": `<?php
namespace App;

use App\VO\CompanyOverview;
use App\VO\ManagerSummary;

function run(): void
{
    new CompanyOverview([new ManagerSummary()]);
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); hasArgTypeIssue(issues) {
		t.Fatalf("expected phpstan-type list alias to accept an array, got %#v", issues)
	}
}

func TestPHPDocTypeAliasParameterRejectsScalar(t *testing.T) {
	files := map[string]string{
		"overview.php": `<?php
namespace App\VO;

/**
 * @phpstan-type ManagerSummaries list<string>
 */
final readonly class CompanyOverview
{
    /** @param ManagerSummaries $managers */
    public function __construct(public array $managers) {}
}
`,
		"caller.php": `<?php
namespace App;

use App\VO\CompanyOverview;

function run(): void
{
    new CompanyOverview('not-an-array');
}
`,
	}
	if issues := runAnalysisLevelOnFiles(t, files, 4); hasArgTypeIssue(issues) {
		t.Fatalf("expected phpstan-type mismatch to remain silent at level 4, got %#v", issues)
	}
	if issues := runAnalysisLevelOnFiles(t, files, 5); !hasArgTypeIssue(issues) {
		t.Fatalf("expected phpstan-type list alias to reject a string, got %#v", issues)
	}
}

func TestMethodArgumentObjectParameterAcceptsClassInstance(t *testing.T) {
	php := `<?php
    namespace Symfony\Component\PropertyAccess\Tests;

    class UninitializedPrivateProperty {
    }

    class PropertyAccessor {
        public function getValue(array|object $objectOrArray, string $propertyPath): mixed {
        }
    }

    class Example {
        private PropertyAccessor $propertyAccessor;

        public function run(): void {
            $this->propertyAccessor->getValue(new UninitializedPrivateProperty(), "uninitialized");
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for class instance passed to object parameter, got: %#v", issues)
	}
}

func TestMethodArgumentTypeNormalizesPhpDocAliasesAndGenerics(t *testing.T) {
	php := `<?php
    class CollectionConsumer {
        /**
         * @param list<string> $names
         * @param class-string<Foo> $className
         * @param boolean $enabled
         * @param integer $count
         */
        public function consume($names, $className, $enabled, $count): void {
        }

        public function run(): void {
            $this->consume(["a"], Foo::class, true, 1);
        }
    }

    class Foo {
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for normalized PHPDoc aliases/generics, got: %#v", issues)
	}
}

func TestConstructorArgumentTypeAcceptsDirectPHPDocLists(t *testing.T) {
	php := `<?php
namespace Example\Catalog;

final class Entry
{
}

final class EntryPage
{
    /**
     * @param list<Entry> $entries
     */
    public function __construct(
        public array $entries,
        public int $page,
    ) {
    }
}

new EntryPage([], 1);
new EntryPage(entries: [new Entry()], page: 2);`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected empty and populated arrays to satisfy direct PHPDoc list parameters, got: %#v", issues)
	}
}

func TestMethodArgumentTypeTreatsCallableLocalTemplateAsConservative(t *testing.T) {
	const source = `<?php
class Options {
    /**
     * @template TDefault
     * @param TDefault $default
     * @return TDefault
     */
    public function get(mixed $default): mixed { return $default; }
}

function useOptions(Options $options): void {
    $options->get('fallback');
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5)
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			t.Fatalf("callable-local template should stay conservative until call-site binding is available, got %#v", issues)
		}
	}
}

func TestMethodArgumentTypeAllowsAliasedPhpunitMockIntersection(t *testing.T) {
	php := `<?php
namespace App\Tests;

use App\Entity\User;
use PHPUnit\Framework\MockObject\MockObject;

class Consumer {
    public function takesUser(User $user): void {
    }
}

class ConsumerTest {
    private User&MockObject $user;
    private Consumer $consumer;

    public function run(): void {
        $this->consumer->takesUser($this->user);
    }
}`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for User&MockObject passed to User, got: %#v", issues)
	}
}

func TestInheritedMethodSignatureUsedForArgumentTypes(t *testing.T) {
	php := `<?php
    class BaseAccessor {
        public function getValue(array|object $objectOrArray, string $propertyPath): mixed {
        }
    }

    class PropertyAccessor extends BaseAccessor {
    }

    class Fixture {
    }

    class Example {
        private PropertyAccessor $propertyAccessor;

        public function run(): void {
            $this->propertyAccessor->getValue(new Fixture(), "value");
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue using inherited method signature, got: %#v", issues)
	}
}

func TestInheritedMethodSignatureDetectsArgumentTypeMismatch(t *testing.T) {
	php := `<?php
    class BaseAccessor {
        public function setCount(int $count): void {
        }
    }

    class Accessor extends BaseAccessor {
    }

    class Example {
        private Accessor $accessor;

        public function run(): void {
            $this->accessor->setCount("bad");
        }
    }`
	issues := analysePHP(t, php)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected A.ARG.TYPE issue using inherited method signature, got: %#v", issues)
	}
}

func TestInheritedGenericMethodReturnTypeIsBoundForArgumentTypes(t *testing.T) {
	php := `<?php
namespace App;

class Record {}

/**
 * @template T
 */
abstract class GenericStore {
    /**
     * @return T|null
     */
    public function lookup(string $id): ?object {}
}

/** @extends GenericStore<Record> */
class RecordStore extends GenericStore {}

class RecordProcessor {
    public function process(Record $record): void {}
}

class Controller {
    private RecordStore $store;
    private RecordProcessor $processor;

    public function run(string $id): void {
        $record = $this->store->lookup($id);
        if (!$record) {
            return;
        }
        $this->processor->process($record);
    }
}`

	nodes, diags := syntax.ParseAST([]byte(php))
	if len(diags) > 0 {
		t.Fatalf("parser errors: %v", diags)
	}
	project := BuildProjectIndex(map[string][]ast.Node{"test.php": nodes})
	method, ok := project.ResolveMethod(`App\RecordStore`, "lookup")
	if !ok || method.ReturnType != `App\Record|null` {
		t.Fatalf("expected bound generic return type, got %#v, %t", method, ok)
	}
	ctx := &AnalysisContext{Resolver: project}
	issues := (&ArgumentTypeRule{}).CheckIssues(nodes, "test.php", ctx)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected bound generic return type to satisfy argument type, got: %#v", issues)
	}
}

func TestPHPDocUnionWithArrayShorthandKeepsScalarArm(t *testing.T) {
	php := `<?php
class Configurator {
    /** @param string|string[] $allowed */
    public function allow(string|array $allowed): void {}

    /** @param string|float[] $size */
    public function resize($size): void {}
}

function configure(Configurator $configurator): void {
    $configurator->allow('class-name');
    $configurator->resize('named-size');
}`
	issues := analysePHPArgTypesWithProject(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected scalar arms of PHPDoc array-shorthand unions to remain accepted, got %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedAfterNullGuardThrow(t *testing.T) {
	php := `<?php
    class DocumentPolicy {
    }

    class Example {
        public function findPolicy(): ?DocumentPolicy {
            return new DocumentPolicy();
        }

        public function getVersionHistory(DocumentPolicy $policy): void {
        }

        public function belongsToWrongCompany(): bool {
            return false;
        }

        public function run(): void {
            $policy = $this->findPolicy();
            if (!$policy || $this->belongsToWrongCompany()) {
                throw $e;
            }

            $this->getVersionHistory($policy);
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after terminating null guard, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedAfterExplicitNullGuardReturn(t *testing.T) {
	php := `<?php
    class DocumentPolicy {
    }

    class Example {
        public function findPolicy(): ?DocumentPolicy {
            return new DocumentPolicy();
        }

        public function getVersionHistory(DocumentPolicy $policy): void {
        }

        public function run(): void {
            $policy = $this->findPolicy();
            if ($policy === null) {
                return;
            }

            $this->getVersionHistory($policy);
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after explicit null guard, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInsideNotNullBranch(t *testing.T) {
	php := `<?php
    class DOMElement {
    }

    class Example {
        public function parseBooleanAttribute(DOMElement $element, string $name, bool $default): bool {
        }

        public function run(?DOMElement $element): void {
            if ($element !== null) {
                $this->parseBooleanAttribute($element, "includeGitInformation", false);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for non-null variable inside !== null branch, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInsideNotIsNullBranch(t *testing.T) {
	php := `<?php
    class DOMElement {
    }

    class Example {
        public function parseBooleanAttribute(DOMElement $element): bool {
        }

        public function run(?DOMElement $element): void {
            if (!is_null($element)) {
                $this->parseBooleanAttribute($element);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for non-null variable inside !is_null branch, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInsideTruthyObjectBranch(t *testing.T) {
	php := `<?php
    class DOMElement {
    }

    class Example {
        public function parseBooleanAttribute(DOMElement $element): bool {
        }

        public function run(?DOMElement $element): void {
            if ($element) {
                $this->parseBooleanAttribute($element);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for non-null variable inside truthy branch, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedAfterLoopBreakNullGuard(t *testing.T) {
	php := `<?php
    class Rule {
    }

    class Example {
        public function propagate(): ?Rule {
            return new Rule();
        }

        public function analyze(Rule $rule): void {
        }

        public function run(): void {
            while (true) {
                $rule = $this->propagate();
                if ($rule === null) {
                    break;
                }

                $this->analyze($rule);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after break null guard in loop body, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedAfterAssertNotNull(t *testing.T) {
	php := `<?php
    class Example {
        public function revert(int $level): void {
        }

        public function run(?int $lastLevel): void {
            assert($lastLevel !== null);

            $this->revert($lastLevel);
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after assert non-null guard, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedAfterAssertNotNullFromImpreciseAssignment(t *testing.T) {
	php := `<?php
    class Example {
        public function revert(int $level): void {
        }

        public function run(): void {
            $lastLevel = null;
            assert($lastLevel !== null);

            $this->revert($lastLevel);
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after assert proves imprecise null assignment non-null, got: %#v", issues)
	}
}

func TestMethodArgumentTypeNotRefinedAfterNonTerminatingNullCheck(t *testing.T) {
	php := `<?php
    class DocumentPolicy {
    }

    class Example {
        public function findPolicy(): ?DocumentPolicy {
            return new DocumentPolicy();
        }

        public function getVersionHistory(DocumentPolicy $policy): void {
        }

        public function run(): void {
            $policy = $this->findPolicy();
            if (!$policy) {
                $fallback = true;
            }

            $this->getVersionHistory($policy);
        }
    }`
	issues := analysePHP(t, php)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected A.ARG.TYPE issue when null check does not terminate, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInsideInstanceofAndBranch(t *testing.T) {
	php := `<?php
    namespace App;

    class UploadedFile {
    }

    class Example {
        public function getDocumentFile(): ?UploadedFile {
            return new UploadedFile();
        }

        public function uploadDocument(UploadedFile $documentFile): void {
        }

        public function run(string $documentSelection): void {
            $documentFile = $this->getDocumentFile();
            if ($documentSelection === "upload" && $documentFile instanceof UploadedFile) {
                $this->uploadDocument($documentFile);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for variable refined by instanceof in true branch, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInRightSideOfAndCondition(t *testing.T) {
	php := `<?php
    namespace App;

    class Shift {
    }

    class Example {
        public function findShift(): ?Shift {
            return new Shift();
        }

        public function isShiftAccessibleToCompany(Shift $shift): bool {
            return true;
        }

        public function run(): void {
            $shift = $this->findShift();
            if ($shift && $this->isShiftAccessibleToCompany($shift)) {
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for variable refined on right side of &&, got: %#v", issues)
	}
}

func TestMethodArgumentTypeAcceptsDateTimeForDateTimeInterface(t *testing.T) {
	php := `<?php
    class Example {
        public function createForWeek(DateTimeInterface $weekEnd): void {
        }

        public function run(): void {
            $weekEnd = new DateTime();
            $this->createForWeek($weekEnd);
        }
    }`
	issues := analysePHPArgTypesWithProject(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected DateTime to satisfy DateTimeInterface, got: %#v", issues)
	}
}

func TestMethodArgumentTypeNotRefinedWithoutInstanceofBranch(t *testing.T) {
	php := `<?php
    namespace App;

    class UploadedFile {
    }

    class Example {
        public function getDocumentFile(): ?UploadedFile {
            return new UploadedFile();
        }

        public function uploadDocument(UploadedFile $documentFile): void {
        }

        public function run(string $documentSelection): void {
            $documentFile = $this->getDocumentFile();
            if ($documentSelection === "upload") {
                $this->uploadDocument($documentFile);
            }
        }
    }`
	issues := analysePHP(t, php)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected A.ARG.TYPE issue without instanceof refinement, got: %#v", issues)
	}
}

func TestMethodArgumentTypeRefinedInsideIsStringAndBranch(t *testing.T) {
	php := `<?php
    class Company {
    }

    class RequestQuery {
        public function get(string $name): bool|float|int|null|string {
            return "abc";
        }
    }

    class Request {
        public RequestQuery $query;
    }

    class Example {
        private Request $request;

        public function getCompany(): Company {
            return new Company();
        }

        public function getDocumentForCompany(string $documentId, Company $company): void {
        }

        public function run(): void {
            $company = $this->getCompany();
            $documentId = $this->request->query->get("documentId");
            if (is_string($documentId) && $documentId !== "") {
                $this->getDocumentForCompany($documentId, $company);
            }
        }
    }`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for variable refined by is_string in true branch, got: %#v", issues)
	}
}

func TestMethodArgumentTypeMatchesNamedArgumentsByParameterName(t *testing.T) {
	php := `<?php
class Example {
    public function save(string $title, int $count): void {
    }

    public function run(): void {
        $this->save(count: 2, title: "ok");
    }
}`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for correctly typed named arguments, got: %#v", issues)
	}
}

func TestMethodArgumentTypeAllowsArrayPassedToByReferenceArrayParameter(t *testing.T) {
	php := `<?php
namespace App\Service\Profile;

class Example {
    public function buildSummary(): void {
        $missingFields = [];
        $totalFields = 0;
        $completedFields = 0;

        $this->trackField(true, "Profile photo", $missingFields, $totalFields, $completedFields);
    }

    /**
     * @param list<string> $missingFields
     */
    private function trackField(
        bool $isComplete,
        string $label,
        array &$missingFields,
        int &$totalFields,
        int &$completedFields,
    ): void {
    }
}`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue for array passed to by-reference array parameter, got: %#v", issues)
	}
}

func TestConstructorArgumentTypeMismatchDetectedForNamedArguments(t *testing.T) {
	php := `<?php
class Response {
    public function __construct(
        int $status = 200,
        array $headers = [],
        ?string $body = null
    ) {
    }

    public function make(): void {
        new self(body: []);
    }
}
`
	issues := analysePHP(t, php)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected A.ARG.TYPE issue for constructor named arg type mismatch, got: %#v", issues)
	}
}

func TestNoFalsePositiveAfterNegatedInstanceofGuard(t *testing.T) {
	// `if (!($x instanceof Foo)) { return; }` narrows $x to Foo afterwards.
	// Passing $x to a method expecting Foo should produce no A.ARG.TYPE issue.
	php := `<?php
class Token {}
class Example {
    public function takesToken(Token $t): void {}

    public function run(?Token $token): void {
        if (!($token instanceof Token)) {
            return;
        }
        $this->takesToken($token);
    }
}
`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after negated instanceof guard, got: %#v", issues)
	}
}

func TestNoFalsePositiveAfterUnparenthesizedNegatedInstanceofGuard(t *testing.T) {
	php := `<?php
class Token {}
class Example {
    public function takesToken(Token $t): void {}

    public function run(?Token $token): void {
        if (!$token instanceof Token) {
            return;
        }
        $this->takesToken($token);
    }
}
`
	issues := analysePHP(t, php)
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected no A.ARG.TYPE issue after unparenthesized negated instanceof guard, got: %#v", issues)
	}
}

func TestArgumentTypeRuleUsesSemanticInferredTypeFact(t *testing.T) {
	const filename = "src/Example.php"
	nodes, argument := parseMethodArgumentFactFixture(t)
	fact := SemanticFact{Key: inferredTypeFactKey(filename, argument), Type: "int", Value: "external"}
	snapshot, err := NewSemanticSnapshot(map[string][]ast.Node{filename: nodes}, []SemanticFact{fact})
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}

	issues := (&ArgumentTypeRule{}).CheckIssues(nodes, filename, snapshot.NewAnalysisContext())
	if hasArgTypeIssue(issues) {
		t.Fatalf("expected inferred-type fact to satisfy int argument, got: %#v", issues)
	}
}

func TestArgumentTypeRuleFallsBackForNonmatchingSemanticFact(t *testing.T) {
	const filename = "src/Example.php"
	nodes, argument := parseMethodArgumentFactFixture(t)
	key := inferredTypeFactKey(filename, argument)
	key.EndOffset++
	snapshot, err := NewSemanticSnapshot(map[string][]ast.Node{filename: nodes}, []SemanticFact{{Key: key, Type: "int"}})
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}

	issues := (&ArgumentTypeRule{}).CheckIssues(nodes, filename, snapshot.NewAnalysisContext())
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected fallback inference to report string passed to int, got: %#v", issues)
	}
}

func TestArgumentTypeRuleUsesSemanticReceiverTypeFact(t *testing.T) {
	const filename = "src/Example.php"
	nodes, receiver := parseMethodReceiverFactFixture(t)
	key := inferredTypeFactKey(filename, receiver)
	reader := &countingFactReader{facts: map[SemanticFactKey]SemanticFact{key: {Key: key, Type: "Service"}}}
	project := BuildProjectIndex(map[string][]ast.Node{filename: nodes})
	ctx := &AnalysisContext{Resolver: project, Facts: reader}

	issues := (&ArgumentTypeRule{}).CheckIssues(nodes, filename, ctx)
	if !hasArgTypeIssue(issues) {
		t.Fatalf("expected receiver fact to resolve Service::takesInt mismatch, got: %#v", issues)
	}
}

func parseMethodArgumentFactFixture(t *testing.T) ([]ast.Node, ast.Node) {
	t.Helper()
	const source = `<?php
class Example {
    public function takesInt(int $value): void {}

    public function run(): void {
        $this->takesInt("bad");
    }
}
`
	return parseMethodArgumentFactFixtureSource(t, source)
}

func parseMethodArgumentFactFixtureSource(t *testing.T, source string) ([]ast.Node, ast.Node) {
	t.Helper()
	nodes, diags := syntax.ParseAST([]byte(source))
	if len(diags) != 0 {
		t.Fatalf("parse errors: %v", diags)
	}
	class, ok := nodes[0].(*ast.ClassNode)
	if !ok || len(class.Methods) != 2 {
		t.Fatalf("expected class with two methods, got %#v", nodes)
	}
	run, ok := class.Methods[1].(*ast.FunctionNode)
	if !ok || len(run.Body) == 0 {
		t.Fatalf("expected run method with statements, got %#v", class.Methods[1])
	}
	statement, ok := run.Body[len(run.Body)-1].(*ast.ExpressionStmt)
	if !ok {
		t.Fatalf("expected final expression statement, got %#v", run.Body[len(run.Body)-1])
	}
	call, ok := statement.Expr.(*ast.MethodCallNode)
	if !ok || len(call.Args) != 1 {
		t.Fatalf("expected one-argument method call, got %#v", statement.Expr)
	}
	return nodes, argumentValue(call.Args[0])
}

func parseMethodReceiverFactFixture(t *testing.T) ([]ast.Node, ast.Node) {
	t.Helper()
	nodes, diags := syntax.ParseAST([]byte(`<?php
class Service {
    public function takesInt(int $value): void {}
}

class Example {
    public function run(): void {
        $service->takesInt("bad");
    }
}
`))
	if len(diags) != 0 {
		t.Fatalf("parse errors: %v", diags)
	}
	class, ok := nodes[1].(*ast.ClassNode)
	if !ok || len(class.Methods) != 1 {
		t.Fatalf("expected Example class with one method, got %#v", nodes)
	}
	method := class.Methods[0].(*ast.FunctionNode)
	statement := method.Body[0].(*ast.ExpressionStmt)
	call, ok := statement.Expr.(*ast.MethodCallNode)
	if !ok || call.Object == nil {
		t.Fatalf("expected method call with receiver, got %#v", statement.Expr)
	}
	return nodes, call.Object
}

func TestArgumentTypesNarrowStrictIntegerEqualityBranches(t *testing.T) {
	const source = `<?php
/** @param int<5, 5> $value */
function exactlyFive(int $value): void {}
function checked(int $value): void {
    exactlyFive($value);
    if ($value === 5) {
        exactlyFive($value);
    }
    if ($value !== 5) {
        return;
    }
    exactlyFive($value);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-equality-narrowing.php": source}, 7)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 {
		t.Fatalf("expected the unrefined argument to fail while both strict equality branches pass, got %#v", issues)
	}
}

func TestArgumentTypesNarrowStrictIntegerEndpointExclusions(t *testing.T) {
	const source = `<?php
/** @param int<6, 10> $value */
function aboveFive(int $value): void {}
/** @param int<5, 9> $value */
function belowTen(int $value): void {}
/** @param int<5, 5> $value */
function exactlyFive(int $value): void {}
/** @param int<10, 10> $value */
function exactlyTen(int $value): void {}
function checkLower(int $value): void {
    aboveFive($value);
    if ($value >= 5 && $value <= 10) {
        if ($value !== 5) { aboveFive($value); } else { exactlyFive($value); }
    }
}
function checkUpper(int $value): void {
    if ($value >= 5 && $value <= 10) {
        if ($value === 10) { exactlyTen($value); } else { belowTen($value); }
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-endpoint-exclusion.php": source}, 7)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 {
		t.Fatalf("expected the unrefined argument to fail while endpoint exclusion branches pass, got %#v", issues)
	}
}

func TestArgumentTypesNarrowStrictIntegerInteriorExclusions(t *testing.T) {
	const source = `<?php
/** @param int<5, 6>|int<8, 10> $value */
function notSeven(int $value): void {}
/** @param int<7, 7> $value */
function exactlySeven(int $value): void {}
function unrefined(int $value): void { notSeven($value); }
function excluded(int $value): void {
    if ($value >= 5 && $value <= 10) {
        if ($value !== 7) { notSeven($value); } else { exactlySeven($value); }
    }
}
function equalityElse(int $value): void {
    if ($value >= 5 && $value <= 10) {
        if ($value === 7) { exactlySeven($value); } else { notSeven($value); }
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"integer-interior-exclusion.php": source}, 7)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 1 {
		t.Fatalf("expected the unrefined argument to fail while both interior-exclusion paths pass, got %#v", issues)
	}
}

func TestMethodScopeUsesRefinedNullablePHPDocParameter(t *testing.T) {
	const source = `<?php
interface ByteReader {
    /** @param ?positive-int $maxBytes */
    public function read(null|int $maxBytes = null): string;
}
final class ReaderAdapter {
    public function __construct(private ByteReader $reader) {}
    /** @param ?positive-int $maxBytes */
    public function read(null|int $maxBytes = null): string {
        return $this->reader->read($maxBytes);
    }
    public function invalid(null|int $maxBytes): string {
        return $this->reader->read($maxBytes);
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"method-phpdoc-param.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 13 {
		t.Fatalf("expected only the unrefined method parameter at line 13 to fail, got %#v", argumentIssues)
	}
}

func TestIntersectionParameterSatisfiesInterfaceArgument(t *testing.T) {
	const source = `<?php
interface Readable {}
interface Writable {}
final class Reader {
    public function __construct(Readable $handle) {}
}
final class Connection {
    public function __construct(private Readable&Writable $handle) {}
    public function reader(): Reader { return new Reader($this->handle); }
}
final class InvalidConnection {
    public function __construct(private Writable $handle) {}
    public function reader(): Reader { return new Reader($this->handle); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"intersection-argument.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 13 {
		t.Fatalf("expected only the non-intersection control on line 13 to fail, got %#v", argumentIssues)
	}
}

func TestInheritedPHPDocParameterRefinesImplementationScope(t *testing.T) {
	const source = `<?php
interface ReaderContract {
    /** @param int<1, max>|null $maxBytes */
    public function read(null|int $maxBytes = null): void;
}
/** @param int<1, max>|null $maxBytes */
function consumeBytes(null|int $maxBytes): void {}
final class ReaderImplementation implements ReaderContract {
    public function read(null|int $maxBytes = null): void { consumeBytes($maxBytes); }
}
function invalidControl(null|int $maxBytes): void { consumeBytes($maxBytes); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"inherited-param-phpdoc.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 11 {
		t.Fatalf("expected only the unrefined control on line 11 to fail, got %#v", argumentIssues)
	}
}

func TestInheritedPHPDocParameterKeepsResolvedNamespace(t *testing.T) {
	const source = `<?php
namespace Vendor\Semver;
interface ConstraintInterface {}
namespace Contract;
use Vendor\Semver\ConstraintInterface;
interface Repository {
    /** @param ConstraintInterface|string|null $constraint */
    public function lookup($constraint): void;
}
namespace Composer\Repository;
use Vendor\Semver\ConstraintInterface;
final class LocalRepository implements \Contract\Repository {
    public function lookup($constraint): void { $this->filter($constraint); }
    private function filter(ConstraintInterface|string|null $constraint): void {}
    public function invalid(int $constraint): void { $this->filter($constraint); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"inherited-param-namespace.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 15 {
		t.Fatalf("expected inherited FQN parameter to remain valid and int control to fail at line 15, got %#v", argumentIssues)
	}
}

func TestNegatedInstanceofAssignmentNarrowsUnionAcrossJoin(t *testing.T) {
	const source = `<?php
interface Constraint {}
final class ConstraintParser {
    public function parse(mixed $constraint): Constraint { return new class implements Constraint {}; }
}
final class Repository {
    public function __construct(private ConstraintParser $parser) {}
    private function filter(Constraint|null $constraint): void {}
    public function lookup(Constraint|string|null $constraint): void {
        if ($constraint !== null && !$constraint instanceof Constraint) {
            $constraint = $this->parser->parse($constraint);
        }
        $this->filter($constraint);
    }
    public function invalid(int $constraint): void { $this->filter($constraint); }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"negated-instanceof-assignment.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 15 {
		t.Fatalf("expected guarded union to narrow and int control to fail at line 15, got %#v", argumentIssues)
	}
}

func TestResourcePredicateNarrowsUnionForArguments(t *testing.T) {
	const source = `<?php
/** @param resource $resource */
function needsResource(mixed $resource): void {}
/** @param resource|object|null $resource */
function guarded(mixed $resource): void {
    if (!is_resource($resource)) { throw new RuntimeException(); }
    needsResource($resource);
}
/** @param resource|object|null $resource */
function invalidControl(mixed $resource): void { needsResource($resource); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"resource-predicate.php": source}, 8)
	var argumentIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argumentIssues = append(argumentIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 10 {
		t.Fatalf("expected resource guard to pass and unguarded control to fail, got %#v", argumentIssues)
	}
}

func TestArgumentTypeNarrowsFalseIsStringPathAfterReplacement(t *testing.T) {
	const source = `<?php
interface ReadHandle {}
final class MemoryHandle implements ReadHandle {}
function consumeHandle(ReadHandle $handle): void {}

function parse(string|ReadHandle $input): void
{
    if (is_string($input)) {
        $input = new MemoryHandle();
    }
    consumeHandle($input);
}

function control(string|ReadHandle $input): void
{
    consumeHandle($input);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 8)
	var argIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argIssues = append(argIssues, issue)
		}
	}
	if len(argIssues) != 1 || argIssues[0].Line != 16 {
		t.Fatalf("expected only the unguarded union control to report, got %#v", argIssues)
	}
}

func TestArgumentTypePreservesLiteralRangeAcrossTernary(t *testing.T) {
	const source = `<?php
/** @param int<0, 255> $value */
function requireByte(int $value): void {}
function run(bool $flag): void
{
    requireByte($flag ? 4 : 0);
    requireByte($flag ? 256 : 0);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 8)
	var argIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argIssues = append(argIssues, issue)
		}
	}
	if len(argIssues) != 1 || argIssues[0].Line != 7 {
		t.Fatalf("expected only the out-of-range ternary arm to fail, got %#v", argIssues)
	}
}

func TestArgumentTypeAppliesReturnVarDocBeforeNestedCalls(t *testing.T) {
	const source = `<?php
final class Target
{
    /** @param non-empty-string|null $scheme */
    public function __construct(public string|null $scheme) {}
}
function annotated(string|null $scheme): Target
{
    /** @var non-empty-string|null $scheme */
    return new Target($scheme);
}
function control(string|null $scheme): Target
{
    return new Target($scheme);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 8)
	var argIssues []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			argIssues = append(argIssues, issue)
		}
	}
	if len(argIssues) != 1 || argIssues[0].Line != 14 {
		t.Fatalf("expected only the unannotated control to report, got %#v", argIssues)
	}
}

func TestReturnVarDocPreservesBareClassTemplateForNestedCalls(t *testing.T) {
	const source = `<?php
function requireArrayKey(int|string $key): void {}
/** @template T of array-key */
class Indexed
{
    /**
     * @param T $key
     * @return T
     */
    private function at(mixed $key): mixed { return $key; }

    /** @return T */
    public function read(mixed $offset): mixed
    {
        if (!is_int($offset) && !is_string($offset)) { throw new InvalidArgumentException(); }
        /** @var T $offset */
        requireArrayKey($offset);
        return $this->at($offset);
    }
}
function invalid(): void { requireArrayKey(new stdClass()); }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"template-return-var.php": source}, 8)
	var argumentIssues []AnalysisIssue
	var returnIssues []AnalysisIssue
	for _, issue := range issues {
		switch issue.Code {
		case "A.ARG.TYPE":
			argumentIssues = append(argumentIssues, issue)
		case "A.RETURN.TYPE":
			returnIssues = append(returnIssues, issue)
		}
	}
	if len(argumentIssues) != 1 || argumentIssues[0].Line != 21 {
		t.Fatalf("expected only the object argument control to fail, got %#v", argumentIssues)
	}
	if len(returnIssues) != 0 {
		t.Fatalf("expected class-template return assertion to remain T, got %#v", returnIssues)
	}
}

func TestCallableParameterAcceptsCallableArrayAndInvokableObject(t *testing.T) {
	const source = `<?php
class Handler {
    public function onEvent(): void {}
    public static function create(): self { return new self(); }
}

class Invokable {
    public function __invoke(): void {}
}

class NotInvokable {}

function register(callable $callback): void {}

function valid(Handler $handler, Invokable $invokable): void {
    register([$handler, 'onEvent']);
    register([Handler::class, 'create']);
    register(['Handler', 'create']);
    register($invokable);
}

function invalid(NotInvokable $plain): void {
    register([1, 2]);
    register(['Handler', 123]);
    register($plain);
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"callable-arrays.php": source}, 5)
	var mismatches []AnalysisIssue
	for _, issue := range issues {
		if issue.Code == "A.ARG.TYPE" {
			mismatches = append(mismatches, issue)
		}
	}
	if len(mismatches) != 3 {
		t.Fatalf("expected only the 3 invalid callable arguments to fail, got %#v", mismatches)
	}
	for _, issue := range mismatches {
		if issue.Line < 23 {
			t.Fatalf("expected valid callable arguments not to report A.ARG.TYPE, got %#v", mismatches)
		}
	}
}

func TestArgumentTypesDeferWhenLiteralSpreadReplacesAnEarlierValue(t *testing.T) {
	for _, spread := range []string{
		"['wrong', 0 => 42]",
		"[3 => 'wrong', '3' => 42]",
		"[3 => 1, 'wrong', 4 => 42]",
	} {
		t.Run(spread, func(t *testing.T) {
			source := "<?php function accept(int ...$values): void {} accept(..." + spread + ");"
			if issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5); hasArgTypeIssue(issues) {
				t.Fatalf("an overwritten array element created a type diagnostic: %+v", issues)
			}
		})
	}
}

func TestConditionalReturnPreservesUncertaintyForUnknownSpread(t *testing.T) {
	params := []ResolvedParam{{Name: "flag", HasDefault: true, DefaultValueType: "false"}}
	args := []ast.Node{&ast.UnpackedArgumentNode{Expr: &ast.VariableNode{Name: "values"}}}
	result := phpDocConditionalReturnTypeForCall("($flag is true ? int : string)", params, args, nil, nil)
	if !result.IsEmpty() {
		t.Fatalf("unresolved spread must leave branch selection open, got %s", result)
	}
}
