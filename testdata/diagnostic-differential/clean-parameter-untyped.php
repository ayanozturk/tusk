<?php

interface Contract6 {
    public function apply(int $x): void;
}

class Implementation6 implements Contract6 {
    public function apply($x): void {}
}
