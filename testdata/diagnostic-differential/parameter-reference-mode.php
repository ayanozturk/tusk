<?php

interface Contract0 {
    public function apply(int $x): void;
}

class Implementation0 implements Contract0 {
    public function apply(int &$x): void {}
}
