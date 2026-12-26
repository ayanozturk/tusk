<?php

interface Signature7 {
    public function apply(): string;
}

class Handler7 implements Signature7 {
    public function apply(): ?string { throw new \Exception(); }
}
