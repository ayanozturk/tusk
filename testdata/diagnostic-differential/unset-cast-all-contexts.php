<?php
function convertLegacyValue(int $value): void
{
    $result = (unset) $value;
    $result = (UnSeT) $value;
    $result = (   unset   ) $value;
    switch ((unset) $value) {
        case (unset) $value:
            $result = (unset) $value;
            switch ($value) {
                case 0:
                    $result = (unset) $value;
                    break;
            }
            break;
    }
    $callback = static fn () => (unset) $value;
    $closure = static function () use ($value) {
        return (unset) $value;
    };
}
