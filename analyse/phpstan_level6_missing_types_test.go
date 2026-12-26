package analyse

import (
	"strings"
	"testing"
)

func TestLevel6MissingTypesUsePHPDocPrecedenceAndNestedTypes(t *testing.T) {
	const source = `<?php
/** @template TValue */
class Container {}

/** @param Container $container */
function missingGeneric(Container $container): void {}

function missingNativeArray(array $items): void {}

/** @param array $items */
function missingDocumentedArray(array $items): void {}

/** @return iterable */
function missingIterableReturn(): iterable { return []; }

/** @param array<int, Container> $items */
function missingNestedGeneric(array $items): void {}

/** @param Container<int> $container */
function cleanGeneric(Container $container): void {}

/** @param array<int, string> $items */
function cleanArray(array $items): void {}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	want := map[string]int{
		level6MissingGenericTypeCode:  2,
		level6MissingIterableTypeCode: 3,
	}
	got := make(map[string]int)
	for _, issue := range issues {
		got[issue.Code]++
	}
	for code, count := range want {
		if got[code] != count {
			t.Fatalf("%s count = %d, want %d; issues: %#v", code, got[code], count, issues)
		}
	}
}

func TestLevel6MissingTypesAreNotReportedAtLevel5(t *testing.T) {
	const source = `<?php
/** @template TValue */
class Container {}
function inspect(Container $container, array $items): iterable { return []; }
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 5)
	for _, issue := range issues {
		if issue.Code == level6MissingGenericTypeCode || issue.Code == level6MissingIterableTypeCode {
			t.Fatalf("level-6 issue reported at level 5: %#v", issues)
		}
	}
}

func TestLevel6MissingDeclarationTypesRespectPHPDocAndSpecialMethods(t *testing.T) {
	const source = `<?php
final class State {
    public $missing;
    /** @var string */
    public $documented;

    public function __construct($value) { $this->documented = $value; }
    public function missing($value) { return $value; }
    /**
     * @param string $value
     * @return string
     */
    public function documented($value) { return $value; }
}

function missing($value) { return $value; }
function clean(mixed $value): void {}

$closure = function ($value) { return $value; };
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	want := map[string]int{
		level6MissingParameterCode: 3,
		level6MissingPropertyCode:  1,
		level6MissingReturnCode:    2,
	}
	got := make(map[string]int)
	for _, issue := range issues {
		got[issue.Code]++
	}
	for code, count := range want {
		if got[code] != count {
			t.Fatalf("%s count = %d, want %d; issues: %#v", code, got[code], count, issues)
		}
	}
}

func TestLevel6MissingIterableTypesUseInheritedContractOnlyWithoutLocalPHPDoc(t *testing.T) {
	const source = `<?php
interface TypedContract {
    /** @return array<string, int> */
    public function items(): array;

    /** @param array<string, int> $items */
    public function accept(array $items): void;
}

class InheritedContract implements TypedContract {
    public function items(): array { return []; }
    public function accept(array $items): void {}
}

class ExplicitWeakContract implements TypedContract {
    /** @return array */
    public function items(): array { return []; }

    /** @param array $items */
    public function accept(array $items): void {}
}

interface ScalarContract {
    public function accept(int $value): void;
}

class UntypedScalarContract implements ScalarContract {
    public function accept($value): void {}
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 2 {
		t.Fatalf("expected only explicit weak PHPDoc declarations to remain missing, got %#v", missing)
	}
	for _, issue := range missing {
		if issue.Line < 15 {
			t.Fatalf("inherited iterable contract should satisfy the child declaration, got %#v", missing)
		}
	}
	missingParameters := filterIssuesByCode(issues, level6MissingParameterCode)
	if len(missingParameters) != 1 {
		t.Fatalf("a scalar contract must not hide an untyped child parameter, got %#v", missingParameters)
	}
}

func TestLevel6MissingIterableTypesDoNotRediagnoseNormalizedInheritedShapes(t *testing.T) {
	const source = `<?php
interface EventMapContract {
    /** @return array<string, string|array{0: string, 1: int}|list<array{0: string, 1?: int}>> */
    public static function events();
}

final class EventMap implements EventMapContract {
    public static function events(): array { return []; }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("a detailed inherited array-shape contract should satisfy the implementation, got %#v", missing)
	}
}

func TestLevel6MissingIterableTypesUseInheritedArraySuffixContract(t *testing.T) {
	const source = `<?php
namespace Framework {
    class Plugin {}
    interface ExtensionContract {
        /** @return Plugin[] */
        public function plugins();
    }
}

namespace App {
    final class Extension implements \Framework\ExtensionContract {
        public function plugins(): array { return []; }
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("an inherited T[] contract should satisfy the implementation, got %#v", missing)
	}
}

func TestLevel6MissingIterableTypesUseAnonymousClassLineage(t *testing.T) {
	const source = `<?php
interface BagContract {
    /** @return string[] */
    public function values();

    /** @param array<string, mixed> $options */
    public function configure(array $options): void;
}

function createBag(): object {
    return new class implements BagContract {
        public function values(): array { return []; }
        public function configure(array $options): void {}
    };
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("anonymous-class overrides should inherit iterable declaration detail, got %#v", missing)
	}
}

func TestLevel6MissingIterableTypesUseTraitInheritedContract(t *testing.T) {
	const source = `<?php
trait TypedItems {
    /** @return array<string, int> */
    public function items(): array { return []; }

    /** @param array<string, int> $items */
    public function replace(array $items): void {}
}

class UsesTrait {
    use TypedItems;
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("trait inherited iterable contract should satisfy child declarations, got %#v", missing)
	}
}

func TestLevel6MissingIterableTypesExpandPhpStanTypeAlias(t *testing.T) {
	const source = `<?php
/**
 * @phpstan-type ItemList list<string>
 */
final class Holder
{
    /** @param ItemList $items */
    public function replace(array $items): void {}
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("phpstan-type alias should supply iterable value type, got %#v", missing)
	}
}

func TestLevel6MissingIterableTypesAcceptEnumMethodsAndInlinePromotedPropertyDocs(t *testing.T) {
	const source = `<?php
enum Language: string
{
    case Primary = 'primary';

    /** @return array<string> */
    public static function values(): array
    {
        return [self::Primary->value];
    }
}

final class Batch
{
    public function __construct(
        /** @var list<string> */
        public array $items,
        /** @var array<string, mixed> */
        public array $metadata,
    ) {
    }
}`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 0 {
		t.Fatalf("enum method and inline promoted-property PHPDoc should supply iterable value types, got %#v", missing)
	}
}

// TestLevel6MissingReturnTypeSpanIsSignatureOnly guards against regressing
// to underlining the entire method body: the diagnostic's span should end
// on the declaration line (after the closing ')' of the parameter list),
// not on the closing '}' several lines later.
func TestLevel6MissingIterableGenericClassesReportMissingIterableValueType(t *testing.T) {
	const source = `<?php
namespace Doctrine\Common\Collections;

/** @template TKey of array-key @template T @extends \IteratorAggregate<TKey, T> */
interface Collection extends \IteratorAggregate {}

namespace App;

use Doctrine\Common\Collections\Collection;

final class User {}

function consumeBareCollection(Collection $items): void {}

/** @param Collection<string, User> $items */
function consumeDocumentedCollection(Collection $items): void {}

function consumeBareIteratorAggregate(\IteratorAggregate $items): void {}

namespace {
/** @template TValue */
final class Box {}

function consumeBareBox(Box $box): void {}
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missingGeneric := filterIssuesByCode(issues, level6MissingGenericTypeCode)
	missingIterable := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missingGeneric) != 1 {
		t.Fatalf("expected only bare Box to report missing generic type, got %#v", missingGeneric)
	}
	if missingGeneric[0].Message != "Generic class Box does not specify its template types." {
		t.Fatalf("unexpected missing generic message: %#v", missingGeneric[0])
	}
	if len(missingIterable) != 2 {
		t.Fatalf("expected bare Collection and IteratorAggregate to report missing iterable value type, got %#v", missingIterable)
	}
	for _, issue := range missingIterable {
		if issue.Code != level6MissingIterableTypeCode {
			t.Fatalf("unexpected issue code %#v", issue)
		}
		if !strings.Contains(issue.Message, "does not specify its value type") {
			t.Fatalf("unexpected missing iterable message: %#v", issue)
		}
	}
}

func TestLevel6AttributedPropertyUsesGenericPHPDoc(t *testing.T) {
	const source = `<?php
namespace Doctrine\Common\Collections;

/** @template TKey of array-key @template T @extends \IteratorAggregate<TKey, T> */
interface Collection extends \IteratorAggregate {}

namespace App;

use Doctrine\Common\Collections\Collection;

final class Item {}

final class Example
{
    /** @var Collection<int, Item> */
    #[Mapping]
    private Collection $items;

    private Collection $untyped;
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingIterableTypeCode)
	if len(missing) != 1 || missing[0].Line != 19 {
		t.Fatalf("expected only the undocumented property at line 19 to report, got %#v", missing)
	}
}

func TestLevel6MissingReturnTypeSpanIsSignatureOnly(t *testing.T) {
	const source = `<?php
class Widget {
    public function bootstrap($value)
    {
        $a = 1;
        $b = 2;
        return $a + $b;
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missing := filterIssuesByCode(issues, level6MissingReturnCode)
	if len(missing) != 1 {
		t.Fatalf("expected exactly one missing-return-type issue, got %#v", missing)
	}
	issue := missing[0]
	if issue.Line != 3 {
		t.Fatalf("expected diagnostic to start on the declaration line 3, got line %d: %#v", issue.Line, issue)
	}
	if issue.EndLine != 3 {
		t.Fatalf("expected diagnostic span to stay on the signature line (3), got EndLine %d spanning into the body: %#v", issue.EndLine, issue)
	}
}

func TestLevel6InheritedPHPDocSignaturesAndConstructorNameMatching(t *testing.T) {
	const source = `<?php
interface GreeterContract {
    /**
     * @param string $name
     * @return string
     */
    public function greet($name);

    public function nativeOnly(int $count): int;
}

class BaseWorker {
    /**
     * @param string $label
     * @param int $retries
     */
    public function __construct($label, $retries) {}
}

class CleanChild extends BaseWorker implements GreeterContract {
    public function __construct($retries, $label) {
        parent::__construct($label, $retries);
    }

    public function greet($name) {
        return $name;
    }

    public function nativeOnly(int $count): int {
        return $count;
    }
}

class FailingChild implements GreeterContract {
    public function greet($name) {
        return $name;
    }

    public function nativeOnly($count): int {
        return (int) $count;
    }

    public function uninherited($value) {
        return $value;
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 6)
	missingParams := filterIssuesByCode(issues, level6MissingParameterCode)
	missingReturns := filterIssuesByCode(issues, level6MissingReturnCode)
	if len(missingParams) != 2 {
		t.Fatalf("expected 2 missing parameter issues (nativeOnly widening + uninherited), got %#v", missingParams)
	}
	if len(missingReturns) != 1 {
		t.Fatalf("expected 1 missing return issue (uninherited), got %#v", missingReturns)
	}
}

func TestLevel6AndLevel8PHPStanVarPrecedenceAndImportedTypeAliases(t *testing.T) {
	files := map[string]string{
		"models.php": `<?php
namespace Models;
class Entry {}
`,
		"contract.php": `<?php
namespace Contracts;
use Models\Entry;

/**
 * @phpstan-type EntryMap array{entry: Entry, tags: list<string>}
 */
interface RegistryContract {
    /** @return EntryMap */
    public function getMap(): array;
}
`,
		"impl.php": `<?php
namespace Impl;
use Contracts\RegistryContract;
use Models\Entry;

/**
 * @phpstan-import-type EntryMap from RegistryContract as LocalMap
 */
class Registry implements RegistryContract {
    /**
     * @var array
     * @phpstan-var LocalMap
     */
    private $map;

    /**
     * @param array $map
     * @phpstan-param LocalMap $map
     */
    public function __construct(array $map) {
        $this->map = $map;
    }

    public function getMap(): array {
        return $this->map;
    }

    /**
     * @phpstan-param LocalMap $map
     */
    public function accept(array $map): void {
        $this->map = $map;
    }
}

function runValid(Registry $r, Entry $e): void {
    $r->accept(['entry' => $e, 'tags' => ['a']]);
}

function runInvalid(Registry $r): void {
    $r->accept('not-an-array');
}
`,
	}
	issues := runAnalysisLevelOnFiles(t, files, 8)
	for _, code := range []string{level2PHPDocClassCode, level6MissingIterableTypeCode, level6MissingPropertyCode, level6MissingParameterCode, level6MissingReturnCode} {
		if got := filterIssuesByCode(issues, code); len(got) != 0 {
			t.Fatalf("expected no %s issues for @phpstan-var/@phpstan-import-type, got %#v", code, got)
		}
	}
	argIssues := filterIssuesByCode(issues, "A.ARG.TYPE")
	if len(argIssues) != 1 {
		t.Fatalf("expected 1 A.ARG.TYPE issue on runInvalid, got %#v", argIssues)
	}
}
