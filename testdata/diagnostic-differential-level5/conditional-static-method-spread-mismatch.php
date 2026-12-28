<?php

class Choice {
    /** @return ($flag is true ? int : string) */
    public static function choose(bool $flag): int|string { return $flag ? 1 : 'wrong'; }
}
function accept(int $value): void {}
accept(Choice::choose(...['flag' => false]));
