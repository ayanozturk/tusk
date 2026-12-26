<?php

declare(strict_types=1);

namespace DiffLevel2ClassConstClean;

final class Reporter
{
    public const FORMAT_TABLE = 'table';
    public const FORMAT_PLAIN = 'plain';
    public const FORMAT_JSON = 'json';

    public const FLAG_A = 1;
    public const FLAG_B = 2;

    /** @var array<string, int> */
    public const WEIGHTS = ['low' => 1, 'high' => 2];

    /**
     * @param self::FORMAT_* $format
     * @param int-mask-of<self::FLAG_*> $flags
     * @param key-of<self::WEIGHTS> $weightKey
     * @return self::FORMAT_*
     */
    public function render(string $format, int $flags, string $weightKey): string
    {
        return $format;
    }

    /**
     * @param int-mask<1, 2, 4> $mask
     * @return int-mask<1, 2, 4>
     */
    public function withMask(int $mask): int
    {
        return $mask;
    }
}
