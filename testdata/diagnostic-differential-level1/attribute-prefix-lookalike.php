<?php
#[\Attribute]
class AttributeLike {}
#[AttributeLike]
class Example {
    public function __construct(string $unused) {}
}
