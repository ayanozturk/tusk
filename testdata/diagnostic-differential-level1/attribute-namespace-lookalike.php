<?php
namespace Demo;
#[\Attribute]
class Attribute {}
#[Attribute]
class Example {
    public function __construct(string $unused) {}
}
