<?php

/** @return ($flag is true ? int : string) */
function choose(bool $flag = false, int $other = 0): int|string { return $flag ? 1 : 'wrong'; }
function accept(int $value): void {}
accept(choose(flag: true));
