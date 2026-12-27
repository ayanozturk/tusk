<?php

/** @param 'red'|'blue' $colour */
function remainingEntryLiteral(string $colour): bool
{
    if ('red' === $colour) {
        return false;
    }
    return 'blue' === $colour;
}
