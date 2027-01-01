<?php
namespace Proof;
class Named {
    public callable
        $single;
    public callable
        $first;
    public callable $second;
    public ?/* retained trivia */callable $nullable;
    public callable /* retained trivia */|string $union;
    public function __construct(
        public ?/* retained trivia */callable
            $promoted,
        callable $ordinary
    ) { $ordinary(); }
}
