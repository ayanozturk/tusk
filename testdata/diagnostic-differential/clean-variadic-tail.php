<?php

interface Signature9 {
    public function apply(int $x, string $y): void;
}

class Handler9 implements Signature9 {
    public function apply(int|string ...$x): void { throw new \Exception(); }
}
