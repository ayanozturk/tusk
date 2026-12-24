<?php
/**
 * @template Value
 * @param list<list<Value>|null> $groups
 * @return Value
 */
function firstGroupValue(array $groups) {
    $first = $groups[0];
    if ($first === null) {
        throw new RuntimeException();
    }
    return $first[0];
}

/** @param list<list<string>> $groups */
function cleanNested(array $groups): string { return firstGroupValue($groups); }

/** @param list<list<string>> $groups */
function wrongNested(array $groups): int {
    return firstGroupValue($groups);
}

/** @param list<list<string>|null> $groups */
function cleanNullableNested(array $groups): string {
    return firstGroupValue($groups);
}

/** @param list<list<string>|null> $groups */
function wrongNullableNested(array $groups): int {
    return firstGroupValue($groups);
}

/** @param list<?list<string>> $groups */
function wrongQuestionNested(array $groups): int {
    return firstGroupValue($groups);
}
