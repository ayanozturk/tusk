<?php

/** @return ($mode is 'small' ? int : string) */
function choose(string $mode = 'small'): int|string { return $mode === 'small' ? 1 : 'wrong'; }
function accept(int $value): void {}
accept(choose());
