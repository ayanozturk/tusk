# PHPStan-compatible rules: level 1

<!-- rule-inventory: level=1 introduced=2 cumulative=5 -->

[Back to the README static-analysis section](../../README.md#static-analysis) · [Open the analyser capability matrix](../analyser-capability-matrix.md)

## Rule inventory

- **Introduced at this level:** 2 registered levelled rules: `Level1.Variables` and `Level1.Core`.
- **Cumulative registered levelled rules:** 5 (including the three level-0 entries).
- **Checked-in differential pack:** 46 cases in `testdata/diagnostic-differential-level1`, pinned to PHPStan 2.4.1.

## Registered rules, one by one

### `Level1.Variables`

**What it checks:** Reports reads of variables that are definitely or possibly undefined according to supported branch and loop flow.

**Why it helps:** Undefined reads often become notices or hide a missed assignment; control-flow analysis catches paths a text search cannot.

**Example that reports:**

```php
<?php
function label(bool $ready): string {
    if ($ready) { $name = "ready"; }
    return $name;
}
```

**A safer form:**

```php
<?php
function label(bool $ready): string {
    $name = "waiting";
    if ($ready) { $name = "ready"; }
    return $name;
}
```

### `Level1.Core`

**What it checks:** Checks selected undefined global constants, unused constructor parameters and closure captures, and redundant isset/empty/null-coalescing checks when types prove their result.

**Why it helps:** These checks expose likely typos and dead inputs, and remove defensive branches that cannot affect the result.

**Example that reports:**

```php
<?php
function mode(): string {
    return APP_MDOE;
}
```

**A safer form:**

```php
<?php
function mode(): string {
    return APP_MODE;
}
```

## Coverage

After `$name = 'count'; $$name = 1;`, reading `$count` is safe. A conditional
write can leave the target undefined. An unknown name does not establish
that any particular variable exists. A by-value closure capture overwritten
by a literal in the first statement is unused. A by-reference write can
change the outer variable and is excluded from this check.

`Level1.Variables` reports always-undefined and possibly-undefined variable reads using joined flow facts. It covers branches, short-circuit condition splitting (`&&`/`and`, `||`/`or`, `!`, `isset`, `empty`, and embedded condition assignments), null-coalescing (`??`, `??=`) LHS suppression, ternaries, bounded loops, `foreach` values read after the loop, `switch`, `try`/`catch`/`finally`, interpolated strings, globals and statics, destructuring, closure captures, references, by-reference outputs on built-ins (including `apcu_fetch`) and typed/local/property method receivers, known-string dynamic reads and writes, `extract`, `compact`, and `isset`/`empty` suppression.

`Level1.Core` adds these PHPStan level-1 checks:

- Undefined global constant reads (`constant.notFound`); PHP magic constants, common core constants such as `DATE_ATOM` and `JSON_ERROR_NONE`, and `match` default arms are recognized as language built-ins.
- Unused non-promoted constructor parameters and unused closure `use` captures. Constructors on classes marked with PHP’s built-in `#[\Attribute]` are exempt. The check resolves imported aliases and grouped or multiline attributes. An unrelated `#[AttributeLike]` or a namespaced class called `Attribute` does not grant the exemption.
- Redundant `isset()`, `empty()`, and `??` checks where the current parameter or PHPDoc type proves the result. An inferred empty array assigned to a mutable local does not by itself prove that a later `empty()` call remains true.

Existing level-0 rule entries also implement cumulative PHPStan behavior with level-dependent reporting:

- `Level0.Invocation` reports extra positional arguments to known functions and constructors starting at level 1; missing required arguments remain level 0. Instantiating a class without a constructor reports `new.noConstructor` at level 0 and above.
- `Level0.Symbols` reports unknown `$this` method/property accesses on classes declaring `__call` or `__get` starting at level 1; PHPStan suppresses those at level 0.

The differential fixtures include clean controls for declared constants and members, used constructor parameters, promoted constructor properties, used closure captures, nullable values, unknown boolean emptiness, and correctly sized calls.

## Boundaries

Variable-flow limitations remain for dynamic calls, dynamic transfer levels, complex dynamic-name expressions, and extension-dependent by-reference signatures. Redundancy checks currently use known function parameter types and do not reproduce all PHPStan expression-flow narrowing. Constant lookup depends on the project index and has incomplete namespace/import edge cases. The optional bleeding-edge `assign.byRefForeachExpr` rule is disabled by PHPStan's default feature-toggle configuration and is outside this default-level pack.

Level 1 includes the cumulative level-0 rule set. Run the reference comparison with:

```sh
go run ./cmd/diagnostic-diff --fixtures testdata/diagnostic-differential-level1 --phpstan-bin /path/to/phpstan
```
