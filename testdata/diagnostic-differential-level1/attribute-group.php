<?php
#[\Attribute]
class Extra {}
#[Extra, \Attribute]
class Example {
    public function __construct(string $unused) {}
}
