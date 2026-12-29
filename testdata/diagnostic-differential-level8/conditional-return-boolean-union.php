<?php
/** @return ($flag is bool ? int : string) */
function choose(true|int $flag): int|string
{
    return is_bool($flag) ? 1 : 'no';
}

function takeString(string $value): void {}

function check(true|int $flag): void
{
    takeString(choose($flag));
}
