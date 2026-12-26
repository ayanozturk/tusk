<?php

interface Signature4 {
    public function apply(): int|string;
}

class Handler4 implements Signature4 {
    public function apply(): int { throw new \Exception(); }
}
