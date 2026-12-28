<?php
function normalValue(int $value): void
{
    $result = (int) $value;
    unset($result);
    $text = '(unset) $value';
    // (unset) $value
    switch ($value) {
        case 0:
            $result = (string) $value;
            unset($result);
            break;
    }
}
