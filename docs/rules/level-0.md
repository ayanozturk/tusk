# PHPStan-compatible rules: level 0

<!-- rule-inventory: level=0 introduced=3 cumulative=3 -->

[Back to the README static-analysis section](../../README.md#static-analysis) · [Open the analyser capability matrix](../analyser-capability-matrix.md)

## Rule inventory

- **Introduced at this level:** 3 registered levelled rules: `Level0.FileWhitespace`, `Level0.PropertyCallableType`, and `Level0.Symbols`.
- **Cumulative registered levelled rules:** 3.
- **Diagnostic families emitted:** `Level0.Symbols`, `Level0.ClassModel`, `Level0.Invocation`, and `Level0.Language`. These are emitted by the level-0 rule entry; they are not additional registered levelled rules.
- **Checked-in differential pack:** 148 cases in `testdata/diagnostic-differential`.

## Registered rules, one by one

### `Level0.FileWhitespace`

**What it checks:** Flags a bare UTF-8 BOM before the first PHP tag and final
whitespace-only inline output in the file, including inside namespace and
`declare` statement lists. These match the stock PHPStan 2.4.1
`FileWhitespaceRule` identifiers `whitespace.bom` and `whitespace.fileEnd`.
It does not flag real HTML, incidental whitespace inside PHP, or whitespace
in the body of a function or conditional merely because it precedes a closing
tag. Source content is required; AST-only callers do not retain the inline
bytes needed for this check.

**Why it helps:** Unintended output can prevent a PHP response from setting
headers, even when the PHP code itself is valid.

**Example that reports:** In this decoded PHP source, the second line break
after the closing tag is part of the response:

```text
<?php echo 1; ?>\n\n
```

**A safer form:** Omit the closing tag in PHP-only files:

```php
<?php echo 1;
```

### PHP 8.5 nonstandard casts

With an explicit Go analysis context PHP version of 8.5, `Level0.Language`
reports the four deprecated native cast spellings: `integer`, `boolean`,
`double`, and `binary`. Case and whitespace do not change the warning.
Earlier PHP targets, including the CLI's existing default 8.3 profile, do
not emit this warning. Trait consumer projection remains unsupported for
this diagnostic.

### `Level0.PropertyCallableType`

**What it checks:** Flags native callable property declarations, including nullable and union arms separated by comments, and promoted properties. Source-backed ordinary findings point to each variable item; promoted findings point to the parameter start. AST-only callers retain their existing spans. Trait consumer projection and qualified owner wording are not covered.

**Why it helps:** PHP does not allow callable as a native property type. Use a Closure property or an explicit method API when that is the intent.

**Example that reports:**

```php
<?php
class Handler {
    public callable $callback;
}
```

**A safer form:**

```php
<?php
class Handler {
    public Closure $callback;
}
```

### `Level0.Symbols`

**What it checks:** Checks selected class-like, function, method, property, constant, attribute, import, and type references against the project symbol index. Its class-model diagnostics also cover selected declaration legality and readonly-property initialization across constructor paths, including `try`/`catch`/`finally`.

**Why it helps:** Catching missing declarations and invalid class contracts before runtime prevents avoidable failures and makes object state guarantees visible.

**Example that reports:**

```php
<?php
class UninitializedValue
{
    public readonly int $value;
}
```

**A safer form:**

```php
<?php
class InitializedInFinally
{
    public readonly int $value;

    public function __construct()
    {
        try {
            throw new RuntimeException();
        } finally {
            $this->value = 1;
        }
    }
}
```

#### Interface method visibility

Interface methods form a public contract. A private or protected declaration,
including an attributed method, reports at the start of that declaration.

```php
<?php
interface Reader {
    protected function read(): string;
}
```

Declare the method as public, or omit visibility to use the public default.
The source-backed check covers named interfaces in file and namespace
declaration lists as well as declarations inside functions, after return,
and in conditional and switch statements. Methods projected into an
interface from an invalid trait-use declaration are not covered.

#### Class-like name and import collisions

`Level0.Symbols` flags a class, interface, trait, enum or class import when
its local name is already occupied. It compares names using PHP's ASCII
case folding. Each namespace block has its own import aliases, and class-like
declarations also carry across blocks of the same namespace in one file.
Function and constant imports use separate name spaces. The check catches
ambiguous names before a PHP file is loaded.

```php
<?php
namespace App;

use Vendor\JsonWriter as Writer;

class Writer {}
```

Rename the class or use an alias such as `ImportedWriter`. The
[rule-class ledger](../phpstan-rule-coverage.md) maps the five stock
`UsedNamesRule` identifiers and their exact source-line proofs.

#### Required method signatures

`Level0.ClassModel` checks native contracts on required interface and
abstract-parent methods. An implementation must accept every input promised
to callers, preserve pass-by-reference mode and static dispatch, and keep
a required native return declaration. PHPDoc refinements are separate.

```php
<?php
interface Writer {
    public function write(int|string $value): void;
}
class NarrowWriter implements Writer {
    public function write(int $value): void {}
}
```

A caller holding a `Writer` may pass a string. Change the implementation to
`write(int|string $value): void` or accept a wider type such as `mixed`.
A variadic replacement must accept each fixed argument it absorbs. For
example, `write(int ...$items)` cannot implement `write(int $id, string $text)`.
The implementation can use `int|string ...$items` to accept both positions.
Return checks also distinguish declaration compatibility from ordinary value
conversion. A method promising `float` cannot be implemented with an `int`
return declaration, and a `string` promise cannot be widened to `mixed`.

Matching covers selected native unions, nullable parameters, omitted types,
scalar types and resolved class hierarchies. Native signatures treat
`iterable` and `array|\Traversable` as equivalent when both branches and any
required nullability are preserved. Every inherited parameter branch must
fit an implementation branch. For example, `A&B` can widen to `A`, while
`(A&B)|null` can widen to `?A`. Adding an intersection requirement or
dropping a union branch narrows the input. Unresolved classes, relative
types such as `self`, competing inherited contracts
and general concrete-parent overrides remain outside the verified scope.
Internal methods with tentative returns are excluded from the missing-return check.

#### Variadic parameter order

`Level0.Language` reports each variadic parameter before the final parameter.
The check runs on the CST for functions, methods, closures, arrow functions,
and property hooks, including hooks on promoted constructor properties and
declarations inside other statements. It keeps the declaration's starting line when attributes or modifiers precede the
signature. A trailing comma does not add a parameter, and argument unpacking
in an expression does not make a parameter variadic.

The check catches declarations PHP cannot execute with the written parameter
order. For example, move the fixed parameter before the variadic parameter.

```php
<?php
function invalidOrder(int ...$items, string $label): void {}
function validOrder(string $label, int ...$items): void {}
```

The matching PHPStan 2.4.1 rule is
`PHPStan\Rules\Functions\VariadicParametersDeclarationRule`, with identifier
`parameter.variadicNotLast`. Tusk reports once per offending parameter in a
trait declaration. PHPStan reports the trait's findings in each consuming
class's context.

#### Reserved class constant name

A class constant cannot be named `class` (including other letter cases).
`Level0.ClassModel` matches the PHPStan rule
`PHPStan\Rules\Constants\ClassAsClassConstantRule` (`classConstant.class`)
at each offending name, including typed and multi-constant declarations.
Using `Type::class` as a value remains valid. Consumer-scoped trait
diagnostics are not yet covered.

#### Final private class constants

A private class constant cannot be overridden, so declaring it final is
invalid. `Level0.ClassModel` matches
`PHPStan\Rules\Constants\FinalPrivateConstantRule`
(`classConstant.finalPrivate`) for named classes, interfaces and enums.
Each offending constant is reported at the statement's start, including an
initial attribute group when present. Exact reporting for trait consumers
and anonymous class display names remains incomplete.

#### Abstract private methods

`Level0.ClassModel` reports explicitly abstract private methods in abstract
classes and interfaces (`method.abstractPrivate`). Such a method cannot be
implemented by a child class. The finding starts at the declaration or first
attribute group. Private abstract trait methods are intentionally allowed by
this stock rule; an implicit private interface method is checked by the
separate interface visibility rule.

```php
<?php
abstract class Reader {
    abstract private function read(): void;
}
// Use protected or public visibility for the abstract method.
```

#### Enum cases outside enums

`Level0.ClassModel` reports a `case` declared as a class, interface or
reachable anonymous-class member (`enum.caseOutsideOfEnum`). A case is an
enum member, not an ordinary class or interface member. Unit and backed enums
remain valid; switch cases are unrelated. Trait consumer contexts and
unproven expression reachability remain outside this partial mapping.

```php
<?php
class Invalid { case Wrong; }
enum Valid { case Correct; }
```

#### Redefined parameters

`Level0.Language` reports each repeated parameter name in a function-like
declaration (`parameter.duplicate`). Parameter names are case-sensitive, and
a duplicate definition makes it unclear which argument binds to the name.
The check reports physical declaration starts, including attributes, and
supports named functions, methods, directly reachable closures/arrow
functions and property hooks. Trait consumer contexts and unproven expression
reachability remain partial.

```php
<?php
function invalid(int $value, int $value): void {}
function valid(int $first, int $second): void {}
```

## Coverage and boundaries

Level 0 provides the baseline symbol, class-model, invocation, and language checks. Coverage includes selected unknown classes, interfaces, functions, methods, properties, constants, attributes, imports, type references, visibility and declaration legality, missing required argument counts, and selected invalid language constructs (including literal `include`/`require` path existence checks, which honor configured `path_mappings` / `AnalysisContext.PathMappings` for container-to-host absolute path prefixes). Function calls resolve a namespace prefix imported through a class-like `use` alias; concrete trait methods can satisfy inherited interface methods. Readonly instance properties must be initialized on every constructor path: direct assignments, complete if/else branches, promoted properties, unconditional `finally` assignments, and complete try/catch branches are covered. Conditional initialization in `finally` remains a diagnostic. Extra positional arguments are enabled at level 1. `Level0.PropertyCallableType` reports native `callable` property types, including nullable, union, and promoted declarations, while PHPDoc callable annotations and native `Closure` types remain valid.

The implementation is intentionally partial compared with PHPStan level 0. Dynamic names, complete built-in and extension signatures, every modern syntax surface, level-1 magic-member diagnostics outside `$this`, and PHPDoc references are not fully covered. Static access through a receiver that is an expression rather than a name (`$this->helper::KIND`, `$items['k']::make()`, `foo()::KIND`, `(new Foo)::KIND`) is not resolved: the receiver is treated as a dynamic class and is never reported as an unknown class. Higher-level type, variable-flow, dead-code, and deprecation checks are excluded when `analysis_level: 0` is selected.

### Unset casts (PHPStan rule-class coverage)

PHP 8.x does not support `(unset) $value`. Level 0 reports supported cases
through `Level0.Language`; use `unset($value)` to remove the variable. The
[rule-class ledger](../phpstan-rule-coverage.md) shows missed switch
contexts and an extra finding after an unconditional return. The class is
not yet fully compatible.

### Strict types declarations (PHPStan rule-class coverage)

`Level0.Language` reports the stock PHPStan identifiers
`declareStrictTypes.value` and `declareStrictTypes.notFirst` for selected
direct declarations. Integer values must be 0 or 1; a valid declaration
must be the first statement. Simple named-function and method body declarations also respect direct
returns. Complex expressions, trait expansion and unproven control-flow
remain outside the supported subset.

### Attribute classes on traits

A trait cannot be an Attribute class. The stock `attribute.trait` diagnostic reports one finding for a trait with a resolved, case-insensitive built-in `Attribute` attribute; grouping or duplicate entries do not multiply findings. Ordinary trait declarations are checked independently of consumers and executable reachability; namespace-local names and aliases are resolved first. Declarations nested inside trait methods require consumer-context expansion and remain unimplemented.

### Interface property declarations

`Level0.ClassModel` reports the stock PHP 8.5 interface property checks in
priority order at each physical declared property, including multi-property
statements and attributes. Interfaces require abstract hooked properties
without non-public read visibility, readonly, static, explicit abstract, final
or final/concrete hooks. Valid getter/setter signatures remain accepted.

### Duplicate named class-like declarations

`Level0.ClassModel` checks directly declared methods, properties, constants
and enum cases, including constructor-promoted property collisions and
physical duplicate-item attribution. Anonymous class naming and the separate
trait consumer rule remain unsupported.

### Invalid lexical closure captures

`Level0.Language` checks directly reachable closures for forbidden `$this`
and superglobal capture names and capture names matching parameters.
By-reference start lines and repeated occurrences are preserved. Trait
consumer contexts and uncertain executable reachability remain partial.
