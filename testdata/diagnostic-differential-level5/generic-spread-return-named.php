<?php

/**
 * @template T
 * @param T $value
 * @return T
 */
function preserve($value) { return $value; }
function accept(int $value): void {}
accept(preserve(...['value' => 'wrong']));
