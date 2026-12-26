<?php
namespace Demo;
use Attribute as Marker;
#[Marker]
class Example {
    public function __construct(string $unused) {}
}
