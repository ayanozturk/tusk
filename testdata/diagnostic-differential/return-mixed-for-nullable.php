<?php

interface Signature12 {
    public function apply(): ?int;
}

class Handler12 implements Signature12 {
    public function apply(): mixed { throw new \Exception(); }
}
