<?php

function takesNone(): void {}
function takesOrdinary(int $value): void {}
function takesOneVariadic(int ...$values): void {}
function takesTrailingVariadic(string $name, int &...$values,): void {}
function takesUnpackedDefault(array $values = [...[1, 2]], int $last = 3): void {}

class ValidVariadicOrder
{
    public function __construct(public int $value, string ...$labels) {}

    public string $name {
        set(string $value) {}
    }
}

$closure = static function (string $name, int ...$values): void {};
$arrow = fn (string $name, int ...$values): string => $name;

$string = '...';
$ordinary = takesOrdinary(...);
$ordinary(...[2]);

class ValidPromotedPropertyHook
{
    public function __construct(public string $name = '' {
        set(string $value) {}
    }) {}
}
