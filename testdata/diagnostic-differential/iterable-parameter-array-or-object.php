<?php

namespace NativeParameter;
interface A {}
interface B {}
interface C extends A {}
interface D {}
interface Contract {
    public function accept(iterable $value): void;
}
class Implementation implements Contract {
    public function accept(array|object $value): void {}
}
