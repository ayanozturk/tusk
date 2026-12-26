<?php

declare(strict_types=1);

namespace DiffLevel2ClassConstMismatch;

final class Reporter
{
    public const FORMAT_TABLE = 'table';
    public const FORMAT_PLAIN = 'plain';

    /**
     * @param MissingReporter::FORMAT_* $badClass
     * @param self::FORMAT_* $badNative
     * @return self::FORMAT_*
     */
    public function broken(string $badClass, int $badNative): int
    {
        return $badNative;
    }
}
