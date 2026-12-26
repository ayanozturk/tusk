<?php

interface Signature11 {
    public function apply(int ...$x): void;
}

class Handler11 implements Signature11 {
    public function apply(int $x = 1, int ...$y): void { throw new \Exception(); }
}
