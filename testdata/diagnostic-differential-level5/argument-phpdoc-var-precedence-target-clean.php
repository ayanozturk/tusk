<?php
function needText(string $value): void {}
function needNumber(int $value): void {}
function assertionTarget(string $old): void {
    /**
     * @var string $old
     * @phpstan-var int
     */
    $new = 1;
    needText($old);
    needNumber($new);
}
