<?php
/** @return ($flag is true ? int : string) */
function choose(bool $flag): int|string { return $flag ? 1 : 'wrong'; }
function accept(int $value): void {}
accept(choose(...[false]));
