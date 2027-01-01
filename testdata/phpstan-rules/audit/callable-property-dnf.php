<?php
namespace Proof;
interface A {}
interface B {}
class Dnf {
    public (A&B)|callable $union;
}
