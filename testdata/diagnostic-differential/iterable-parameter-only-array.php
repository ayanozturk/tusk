<?php
namespace IterableContracts;

interface Contract2 {
    public function run(iterable $items): void;
}
class Implementation2 implements Contract2 {
    public function run(array $items): void { throw new \RuntimeException(); }
}
