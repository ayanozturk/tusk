<?php
class Pet {}
class Puppy extends Pet {}

interface Contract7 {
    public function apply(Puppy $x): void;
}

class Implementation7 implements Contract7 {
    public function apply(Pet $x): void {}
}
