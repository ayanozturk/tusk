<?php

interface Signature6 {
    public function apply(): iterable;
}

class Handler6 implements Signature6 {
    public function apply(): array { throw new \Exception(); }
}
