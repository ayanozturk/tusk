<?php

namespace NativeParameter;
interface A {}
interface B {}
interface C extends A {}
interface D {}
interface Contract {
    public function accept((A&B)|D $value): void;
}
class Implementation implements Contract {
    public function accept(A|D $value): void {}
}
