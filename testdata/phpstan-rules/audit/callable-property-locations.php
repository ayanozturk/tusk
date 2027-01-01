<?php
namespace Proof;
class Named {
    public callable
        $single;
    public callable
        $first,
        $second;
    public ?/* retained trivia */CaLlAbLe $nullable;
    public callable /* retained trivia */|string $union;
    public function __construct(
        public ?/* retained trivia */callable
            $promoted,
        callable $ordinary
    ) {}
}
