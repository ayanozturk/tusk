<?php
namespace IterableContracts;

interface Contract1 {
    public function run(?iterable $items): void;
}
class Implementation1 implements Contract1 {
    public function run(array|\Traversable $items): void { throw new \RuntimeException(); }
}
