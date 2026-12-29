<?php
/**
 * @template Item
 * @param non-empty-list<Item> $values
 * @return Item
 */
function literalListTemplateFirst(array $values) { return $values[0]; }

function takeLiteralListTemplateIntOrString(int|string $value): void {}
function useGoodLiteralListTemplateArgument(): void
{
    takeLiteralListTemplateIntOrString(literalListTemplateFirst([2, 'text']));
}
