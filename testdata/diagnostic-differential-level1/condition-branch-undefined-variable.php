<?php

function checkConditionBranches(string $path, bool $flag): void
{
    if ($flag && false !== $pos = strrpos($path, '/')) {
        echo $pos;
    }
    echo $pos;

    if ($flag) {
        $guarded = 'ok';
    }
    if (!isset($guarded)) {
        echo $guarded;
    }
}
