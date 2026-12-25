<?php

interface Contract2 {
    public function apply(int $x): void;
}

class Implementation2 implements Contract2 {
    public function apply(float $x): void {}
}
