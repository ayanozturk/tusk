<?php
/** @template-covariant T */
interface Box {}

/**
 * @template T
 * @implements Box<T>
 */
class Wrapper implements Box {}

/**
 * @template T
 * @extends Wrapper<T>
 */
class NestedWrapper extends Wrapper {}

/** @template T of Box<string> */
class Bound {}

/** @param Bound<NestedWrapper<string>> $box */
function acceptsNested($box): void {}
