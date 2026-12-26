<?php
namespace IterableContracts;

interface Contract0 {
    public function run(iterable $items): void;
}
class Implementation0 implements Contract0 {
    public function run(array|\Traversable $items): void { throw new \RuntimeException(); }
}
