<?php

interface Contract4 {
    public function apply(int|string $x): void;
}

class Implementation4 implements Contract4 {
    public function apply(int $x): void {}
}
