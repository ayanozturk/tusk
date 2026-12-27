<?php
namespace IterableContracts;

interface Contract5 {
    public function run(iterable $items): \Traversable;
}
class Implementation5 implements Contract5 {
    public function run(iterable $items): iterable { throw new \RuntimeException(); }
}
