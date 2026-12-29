<?php
/** @return ($flag is not true ? string : int) */
function choose(false|int|true $flag): int|string
{
    return $flag === true ? 1 : 'no';
}

function takeString(string $value): void {}

function check(false|int $flag): void
{
    takeString(choose($flag));
    takeString(choose(false));
}
