<?php
namespace IterableContracts;

interface Contract4 {
    public function run(iterable $items): array|\Traversable;
}
class Implementation4 implements Contract4 {
    public function run(iterable $items): iterable { throw new \RuntimeException(); }
}
