<?php

/** @param 'red'|'blue' $colour */
function entryReturnWithAssertion($colour): bool
{
    /** @var 'green' $colour */
    return $colour === 'red'
        || $colour === 'blue';
}
