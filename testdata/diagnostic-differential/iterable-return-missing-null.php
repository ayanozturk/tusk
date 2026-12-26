<?php
namespace IterableContracts;

interface Contract6 {
    public function run(iterable $items): array|\Traversable;
}
class Implementation6 implements Contract6 {
    public function run(iterable $items): ?iterable { throw new \RuntimeException(); }
}
