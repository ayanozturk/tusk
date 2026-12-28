<?php

class Choice {
    /** @return ($flag is true ? int : string) */
    public static function choose(bool $flag = true): int|string { return $flag ? 1 : 'wrong'; }
}
function accept(int $value): void {}
accept(Choice::choose());
