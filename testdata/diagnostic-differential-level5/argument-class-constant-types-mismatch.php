<?php

declare(strict_types=1);

namespace DiffLevel5ClassConstMismatch;

final class Reporter
{
    public const FORMAT_TABLE = 'table';
    public const FORMAT_PLAIN = 'plain';
    public const FLAG_A = 1;
    public const FLAG_B = 2;

    /**
     * @param self::FORMAT_* $format
     * @param int-mask-of<self::FLAG_*> $flags
     */
    public function render(string $format, int $flags): void
    {
    }
}

function useReporter(Reporter $reporter): void
{
    $reporter->render('xml', 1);
    $reporter->render('table', 'bad');
}
