<?php

/** @return ($mode is null ? string : int) */
function choose(?int $mode = null): int|string { return $mode === null ? 'wrong' : 1; }
function accept(int $value): void {}
accept(choose());
