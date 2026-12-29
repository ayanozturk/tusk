<?php

#[VariadicOrderMarker]
function variadicsBeforeLast(
    int &...$first,
    string ...$second,
    bool ...$last,
): void {}

abstract class VariadicOrderClass
{
    abstract protected
    function reorder(int ...$first, string $last): void;
}

interface VariadicOrderContract
{
    public function reorder(int ...$first, string $last): void;
}

trait VariadicOrderTrait
{
    public function reorder(int ...$first, string $last): void {}
}

enum VariadicOrderEnum
{
    case Entry;

    public function reorder(int ...$first, string $last): void {}
}

class VariadicOrderTraitUser { use VariadicOrderTrait; }

new class {
    public function reorder(int ...$first, string $last): void {}
};

$closure = #[VariadicOrderMarker]
    static function (int ...$first, string $last): void {};

$arrow = static
    fn (int ...$first, string $last): string => $last;

class VariadicOrderHooked
{
    public string $name {
        #[VariadicOrderMarker]
        final set(string ...$first, string $last) {}
    }
}

switch (1) {
    case 1:
        function nestedVariadicOrder(int ...$first, string $last): void {}
}

#[\Attribute]
class VariadicOrderMarker {}

class VariadicOrderPromotedHook
{
    public function __construct(public string $name {
        set(string ...$first, string $last) {}
    }) {}
}
