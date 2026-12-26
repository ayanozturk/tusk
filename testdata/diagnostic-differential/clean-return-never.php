<?php

interface Signature3 {
    public function apply(): void;
}

class Handler3 implements Signature3 {
    public function apply(): never { throw new \Exception(); }
}
