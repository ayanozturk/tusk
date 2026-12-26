<?php

interface Signature2 {
    public function apply(): float|string;
}

class Handler2 implements Signature2 {
    public function apply(): int|string { throw new \Exception(); }
}
