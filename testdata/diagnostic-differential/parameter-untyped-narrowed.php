<?php

interface Contract1 {
    public function apply($x): void;
}

class Implementation1 implements Contract1 {
    public function apply(int $x): void {}
}
