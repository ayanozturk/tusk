<?php

interface Signature10 {
    public function apply(int $x, int $y, string $z): void;
}

class Handler10 implements Signature10 {
    public function apply(int $x, int ...$y): void { throw new \Exception(); }
}
