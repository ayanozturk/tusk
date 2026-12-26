<?php

interface Signature1 {
    public function apply(): string;
}

class Handler1 implements Signature1 {
    public function apply(): mixed { throw new \Exception(); }
}
