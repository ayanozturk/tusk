<?php

interface Signature5 {
    public function apply(): bool;
}

class Handler5 implements Signature5 {
    public function apply(): false { throw new \Exception(); }
}
