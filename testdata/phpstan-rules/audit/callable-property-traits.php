<?php
namespace Proof;
trait Unused {
    public callable $notProjected;
}
trait Shared {
    public callable $projected;
}
class First { use Shared; }
class Second { use Shared; }
