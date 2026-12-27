# PHPStan-compatible rules: level 4

<!-- rule-inventory: level=4 introduced=4 cumulative=30 -->

[Back to the README static-analysis section](../../README.md#static-analysis) · [Open the analyser capability matrix](../analyser-capability-matrix.md)

## Rule inventory

- **Introduced at this level:** 4 registered levelled rules: `Generic.CodeAnalysis.UnreachableCode`, `Level4.UnusedMethodResult`, `Level4.ExhaustiveStringOr` and `Level4.CertainStringIdentity`.
- **Cumulative registered levelled rules:** 30.
- **Checked-in differential pack:** 23 cases in `testdata/diagnostic-differential-level4`.

## Registered rules, one by one

### `Level4.UnusedMethodResult`

**What it checks:** Reports discarded calls to `getMessage()`, `getCode()`, `getFile()`, `getLine()`, `getTrace()`, `getTraceAsString()` and `getPrevious()` on `Exception`, `Error` or `Throwable`. It also checks inherited getters and nullsafe calls when the receiver resolves to a single class. Echoed results, arguments, assignments and unrelated same-name methods are excluded.

**Why it helps:** Reading the message alone leaves the failure unreported. Log, display or return it where appropriate.

**Example that reports:**

```php
<?php
function report(Exception $failure): void {
    $failure->getMessage();
}
```

**A safer form:**

```php
<?php
function report(Exception $failure): void {
    error_log($failure->getMessage());
}
```

### `Generic.CodeAnalysis.UnreachableCode`

**What it checks:** Reports selected statements after a terminating return or throw that cannot be reached.

**Why it helps:** Unreachable statements never run and can hide misplaced logic or stale code.

**Example that reports:**

```php
<?php
function value(): int {
    return 1;
    echo "never";
}
```

**A safer form:**

```php
<?php
function value(): int {
    echo "before return";
    return 1;
}
```

### `Level4.ExhaustiveStringOr`

**What it checks:** Reports a direct entry return using two strict `===` string comparisons joined by `||` when both compare the same parameter and cover exactly its two PHPDoc alternatives.

**Why it helps:** An apparently selective condition that always succeeds can hide a missing case or stale logic.

**Example that reports:**

```php
<?php
/** @param 'red'|'blue' $colour */
function isSupported(string $colour): bool {
    return $colour === 'red' || $colour === 'blue';
}
```

If every documented value really is supported, return `true` directly.

### `Level4.CertainStringIdentity`

**What it checks:** Reports the always-true right comparison of the exhaustive entry disjunction above.

**Why it helps:** Short-circuit evaluation leaves only one possible value on the right. The second comparison is redundant under the function's parameter contract.

**Example that reports:**

```php
<?php
/** @param 'red'|'blue' $colour */
function isSupported(string $colour): bool {
    return $colour === 'red'
        || $colour === 'blue';
}
```

If the declaration is correct, the function can just return `true`.

## Coverage and boundaries

The two literal-entry rules trust only explicitly documented pairs of distinct, unescaped string values on a required, non-variadic, by-value parameter. An inline PHPDoc assertion on the return, a missing terminating semicolon, parser recovery in the production CST, or any earlier statement makes the check inapplicable. Looser operators, incompatible native hints, longer conditions and general flow-sensitive tautologies (including comparisons after a terminating guard) are not covered. The pinned differential fixtures distinguish incomplete, different-parameter, reassigned and non-terminating controls from the explicitly unsupported guard and inline-assertion cases.

`Generic.CodeAnalysis.UnreachableCode` reports selected statements that cannot execute after terminating control flow, such as `return` and `throw`. The pinned PHPStan 2.4.1 differential pack covers both terminators, a clean conditional-return control, and confirms that `value-of` and quoted PHPDoc string argument mismatches, including assignment, branch-join, and strict-comparison controls, remain silent at level 4 before argument checking begins at level 5. Exact PHPDoc string return and property mismatches report through the level-3 return/property checks; their argument mismatch control remains gated until level 5. This is a focused dead-code check, not a complete reachability proof for every PHP construct or path-sensitive condition.

Levels 0 through 3 are cumulative.
