<?php
namespace IterableContracts;

interface Contract3 {
    public function run(iterable $items): void;
}
class Implementation3 implements Contract3 {
    public function run(\Traversable $items): void { throw new \RuntimeException(); }
}
