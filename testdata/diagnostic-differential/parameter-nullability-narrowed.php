<?php

interface Contract3 {
    public function apply(?string $x): void;
}

class Implementation3 implements Contract3 {
    public function apply(string $x): void {}
}
