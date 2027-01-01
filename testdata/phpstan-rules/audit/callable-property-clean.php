<?php
namespace Proof;
interface A {}
interface B {}
class Clean {
    /** @var callable(): void */
    public $docOnly;
    public \Closure $closure;
    public (A&B)|null $dnf;
    public function accepts(callable $ordinary): void { $ordinary(); }
}
