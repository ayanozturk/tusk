<?php

interface Contract5 {
    public function apply(int $x): void;
}

class Implementation5 implements Contract5 {
    public function apply(int|string $x): void {}
}
