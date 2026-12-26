<?php
function testWrites(bool $cond, string $unknown): void {
    $name = 'conditionalTarget';
    if ($cond) { $$name = 1; }
    echo $conditionalTarget;
    $$unknown = 1;
    echo $unrelated;
    $name = 'readBeforeWrite';
    $$name = $readBeforeWrite;
    echo $readBeforeWrite;
}
