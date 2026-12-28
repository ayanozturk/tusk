<?php

class Choice {
    /** @return ($flag is true ? int : string) */
    public function choose(bool $flag = false): int|string { return $flag ? 1 : 'wrong'; }
}
function accept(int $value): void {}
accept((new Choice())->choose());
