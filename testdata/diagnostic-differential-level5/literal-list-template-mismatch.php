<?php
/**
 * @template Item
 * @param non-empty-list<Item> $values
 * @return Item
 */
function literalListTemplateFirst(array $values) { return $values[0]; }

function takeLiteralListTemplateInt(int $value): void {}
function useBadLiteralListTemplateArgument(): void
{
    takeLiteralListTemplateInt(literalListTemplateFirst(['wrong']));
}
