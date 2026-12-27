<?php

/** @param 'red'|'blue' $colour */
function exhaustiveEntryDisjunction($colour): bool
{
    return $colour === 'red'
        || $colour === 'blue';
}
