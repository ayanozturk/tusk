package analyse

import "testing"

func TestLevel1CoreAcceptsMagicConstantsAndMatchDefault(t *testing.T) {
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": `<?php
namespace Demo;

function magicConstants(): string {
    return __DIR__ . __FILE__ . __LINE__ . __NAMESPACE__ . __FUNCTION__;
}

function matchDefault(): string {
    return match (true) {
        default => 'fallback',
    };
}

class MagicConstantContext {
    public function values(): string { return __CLASS__ . __METHOD__; }
}

trait MagicConstantTrait {
    public function traitName(): string { return __TRAIT__; }
}
`}, 1)
	if hasIssueContaining(issues, level1CoreCode, "Constant") {
		t.Fatalf("PHP magic constants and a match default arm must not be treated as undefined constants, got %#v", issues)
	}
}

func TestLevel1ExtraArgumentsAndMagicMemberLevelGates(t *testing.T) {
	files := map[string]string{"test.php": `<?php
function takesOne(int $value): void {}
takesOne(1, 2);
class MagicMembers {
    public function __call(string $name, array $arguments): mixed { return null; }
    public function __get(string $name): mixed { return null; }
    public function run(): void { $this->missingMethod(); $value = $this->missingProperty; }
}
class NoConstructor {}
new NoConstructor(1);
`}
	levelZero := runAnalysisLevelOnFiles(t, files, 0)
	if hasIssueContaining(levelZero, level0InvocationCode, "at most") {
		t.Fatalf("level 0 should allow extra positional arguments, got %#v", levelZero)
	}
	if !hasIssueContaining(levelZero, level0InvocationCode, "does not have a constructor") {
		t.Fatalf("level 0 should report arguments to a class with no constructor, got %#v", levelZero)
	}
	if hasIssueContaining(levelZero, level0SymbolsCode, "undefined method MagicMembers::missingMethod") || hasIssueContaining(levelZero, level0SymbolsCode, "undefined property MagicMembers::$missingProperty") {
		t.Fatalf("level 0 should honor magic member fallback, got %#v", levelZero)
	}
	levelOne := runAnalysisLevelOnFiles(t, files, 1)
	if !hasIssueContaining(levelOne, level0InvocationCode, "at most") {
		t.Fatalf("level 1 should report extra arguments, got %#v", levelOne)
	}
	if !hasIssueContaining(levelOne, level0InvocationCode, "does not have a constructor") {
		t.Fatalf("level 1 should retain the no-constructor diagnostic, got %#v", levelOne)
	}
	if !hasIssueContaining(levelOne, level0SymbolsCode, "undefined method MagicMembers::missingMethod") || !hasIssueContaining(levelOne, level0SymbolsCode, "undefined property MagicMembers::$missingProperty") {
		t.Fatalf("level 1 should report unknown magic members, got %#v", levelOne)
	}
}

func TestLevel1CoreResolvesDefineConstants(t *testing.T) {
	files := map[string]string{
		"constants.php": `<?php
define('TOP_LEVEL_CONST', 1);
if (!defined('GUARDED_CONST')) {
    define('GUARDED_CONST', 2);
}
defined('OR_GUARDED_CONST') || define('OR_GUARDED_CONST', 3);
`,
		"usage.php": `<?php
namespace App;

function readAll(): int {
    return TOP_LEVEL_CONST + GUARDED_CONST + OR_GUARDED_CONST;
}

function readMissing(): int {
    return UNDEFINED_GLOBAL_CONST;
}
`,
	}
	issues := runAnalysisLevelOnFiles(t, files, 1)
	for _, name := range []string{"TOP_LEVEL_CONST", "GUARDED_CONST", "OR_GUARDED_CONST"} {
		if hasIssueContaining(issues, level1CoreCode, name) {
			t.Fatalf("expected define() constant %s to resolve, got %#v", name, issues)
		}
	}
	if !hasIssueContaining(issues, level1CoreCode, "UNDEFINED_GLOBAL_CONST") {
		t.Fatalf("expected genuinely undefined constant to still be reported, got %#v", issues)
	}
}

func TestUnusedConstructorInputsAndNestedCapture(t *testing.T) {
	const source = `<?php
#[\Attribute]
class Marker {
    public function __construct(string $attributeParam) {}
}
class Service {
    public function __construct(string $captured, int $ignored) {
        $closure = function () use ($captured) { echo $captured; };
    }
}
`
	issues := runAnalysisLevelOnFiles(t, map[string]string{"test.php": source}, 1)
	core := filterIssuesByCode(issues, level1CoreCode)
	if len(core) != 1 || !hasIssueContaining(core, level1CoreCode, "unused parameter $ignored") {
		t.Fatalf("unexpected unused input diagnostics: %+v", core)
	}
}

func TestConstructorAttributeIdentityWithoutSource(t *testing.T) {
	const source = `<?php
namespace First {
    use Attribute as Marker;
    #[Marker]
    class Exempt { public function __construct(int $value) {} }
}
namespace Second {
    #[\Attribute]
    class Marker {}
    #[Marker]
    class Normal { public function __construct(int $value) {} }
}`
	nodes := parseControlFlowPHP(t, source)
	issues := checkLevel1Core("attributes.php", nodes, &AnalysisContext{})
	if len(issues) != 1 || issues[0].Line != 11 || !hasIssueContaining(issues, level1CoreCode, `Second\Normal has an unused parameter $value`) {
		t.Fatalf("unexpected constructor diagnostics: %+v", issues)
	}
}
