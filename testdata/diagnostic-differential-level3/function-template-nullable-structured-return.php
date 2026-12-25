<?php
/**
 * @template Value
 * @param list<Value>|null $values
 * @return Value
 */
function firstProvidedValue(?array $values) {
    if ($values === null) {
        throw new RuntimeException();
    }
    return $values[0];
}

/** @param list<string> $values */
function clean(array $values): string { return firstProvidedValue($values); }

/** @param list<string> $values */
function wrong(array $values): int { return firstProvidedValue($values); }
