<?php

interface Signature8 {
    public function apply(int $x, string $y): void;
}

class Handler8 implements Signature8 {
    public function apply(int ...$x): void { throw new \Exception(); }
}
