<?php

class Box {
    /**
     * @template T
     * @param T $value
     * @return T
     */
    public function preserve($value) { return $value; }
}
function accept(int $value): void {}
accept((new Box())->preserve(...['wrong']));
