<?php

interface Signature0 {
    public function apply(): float;
}

class Handler0 implements Signature0 {
    public function apply(): int { throw new \Exception(); }
}
