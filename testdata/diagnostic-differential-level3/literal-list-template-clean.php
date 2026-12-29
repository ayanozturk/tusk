<?php
/**
 * @template Item
 * @param non-empty-list<Item> $values
 * @return Item
 */
function literalListTemplateFirst(array $values) { return $values[0]; }

function goodLiteralListTemplateReturn(): int
{
    return literalListTemplateFirst(values: [2, 3]);
}
