<?php
namespace NullableNestedArgument;

/**
 * @template Value of string
 * @param list<list<Value>|null> $groups
 * @return Value
 */
function pick(array $groups) {
    return $groups[0][0] ?? throw new \RuntimeException();
}

/** @param list<list<string>> $groups */
function clean(array $groups): string {
    return pick($groups);
}

/** @param list<list<int>> $groups */
function wrong(array $groups): void {
    pick($groups);
}
