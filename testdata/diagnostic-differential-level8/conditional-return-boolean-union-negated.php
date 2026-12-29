<?php
/** @return ($flag is not bool ? string : int) */
function choose(false|int $flag): int|string
{
    return is_bool($flag) ? 1 : 'no';
}

function takeString(string $value): void {}

function check(false|int $flag): void
{
    takeString(choose($flag));
}
