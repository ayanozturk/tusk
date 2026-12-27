<?php

/** @param 'red'|'blue'|'green' $colour */
function incompleteEntryDisjunction($colour): bool
{
    return $colour === 'red'
        || $colour === 'blue';
}

/**
 * @param 'red'|'blue' $left
 * @param 'red'|'blue' $right
 */
function distinctEntryParameters($left, $right): bool
{
    return $left === 'red'
        || $right === 'blue';
}

/** @param 'red'|'blue' $colour */
function reassignedEntryParameter($colour, string $input): bool
{
    if ($colour === 'red') {
        return false;
    }
    $colour = $input;
    return $colour === 'blue';
}

/** @param 'red'|'blue' $colour */
function entryGuardDoesNotExit($colour): bool
{
    if ($colour === 'red') {
        echo $colour;
    }
    return $colour === 'blue';
}
