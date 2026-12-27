<?php
namespace IterableContracts;

interface Contract7 {
    public function run(iterable $items): array|\Traversable|null;
}
class Implementation7 implements Contract7 {
    public function run(iterable $items): ?iterable { throw new \RuntimeException(); }
}
