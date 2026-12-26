<?php

declare(strict_types=1);

namespace DiffLevel5ClassConstClean;

final class Reporter
{
    public const FORMAT_TABLE = 'table';
    public const FORMAT_PLAIN = 'plain';
    public const FLAG_A = 1;
    public const FLAG_B = 2;

    /**
     * @param self::FORMAT_* $format
     * @param int-mask-of<self::FLAG_*> $flags
     * @return self::FORMAT_*
     */
    public function render(string $format, int $flags): string
    {
        return $format;
    }
}

function useReporter(Reporter $reporter): string
{
    $first = $reporter->render('table', 1);
    $second = $reporter->render(Reporter::FORMAT_PLAIN, Reporter::FLAG_A);

    return $first . $second;
}
